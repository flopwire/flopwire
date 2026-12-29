package devicesync

import (
	"context"
	"errors"
	"fmt"

	"github.com/flopwire/flopwire/internal/fsprobe"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/flopwire/flopwire/internal/transcript"
)

func TestSchedulerNoWorkProof(t *testing.T) {
	for _, scenario := range []string{"unchanged", "append", "replace", "same size rewrite", "parent metadata", "racy", "missing", "no watermark", "unknown ctime", "metadata", "repository", "unreported repository", "tail", "zero tail unacked", "old pending", "lost current", "protected", "bounded", "resume", "export", "store error"} {
		t.Run(scenario, func(t *testing.T) {
			e := newEnv(t, Config{}, 1<<20)
			sp := e.spec("quiet.jsonl", transcript.StorageJSONLAppend)
			if err := os.WriteFile(sp.Path, nil, 0600); err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			if err := e.sy.Sync(ctx, sp); err != nil {
				t.Fatal(err)
			}
			src := mustSource(t, e, sp)
			// Make a synthetic old sample without waiting for filesystem timestamp
			// granularity. The unchanged tuple remains the real file's metadata.
			w := *src.Watermark
			w.SampledAt = w.Identity.CTime + int64(3*time.Second)
			if err := e.store.setWatermark(ctx, src, &w); err != nil {
				t.Fatal(err)
			}
			sql := func(q string, args ...any) {
				t.Helper()
				if _, err := e.store.db.Exec(q, args...); err != nil {
					t.Fatal(err)
				}
			}
			j := &job{spec: sp}
			bounded := false
			switch scenario {
			case "append":
				appendFile(t, sp.Path, []byte("{}\n"))
			case "replace":
				if err := os.Rename(sp.Path, sp.Path+".old"); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(sp.Path, nil, 0600); err != nil {
					t.Fatal(err)
				}
			case "same size rewrite":
				if err := os.WriteFile(sp.Path, []byte("x"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Truncate(sp.Path, 0); err != nil {
					t.Fatal(err)
				}
			case "parent metadata":
				j.spec.Parent = "/synthetic/parent"
			case "racy":
				w.SampledAt = w.Identity.CTime
				if err := e.store.setWatermark(ctx, src, &w); err != nil {
					t.Fatal(err)
				}
			case "missing":
				if err := os.Remove(sp.Path); err != nil {
					t.Fatal(err)
				}
			case "no watermark":
				sql("UPDATE devsync_sources SET watermark=NULL")
			case "unknown ctime":
				w.Identity.CTime = 0
				if err := e.store.setWatermark(ctx, src, &w); err != nil {
					t.Fatal(err)
				}
			case "metadata":
				j.spec.Parser += "changed"
			case "repository":
				j.spec.Checkout = "/synthetic/new"
			case "unreported repository":
				sp.Checkout = "/synthetic/repo"
				j.spec = sp
				if _, err := e.store.source(ctx, sp.Path, &sp); err != nil {
					t.Fatal(err)
				}
			case "tail":
				sql("UPDATE devsync_gens SET tail_size=1")
			case "zero tail unacked":
				sql("UPDATE devsync_gens SET tail_acked=0")
			case "old pending":
				sql("UPDATE devsync_gens SET generation=-1,tail_acked=0")
				sql("INSERT INTO devsync_gens (source_id,generation,file_id,size,change_time,captured_at,entries,tail_offset,tail_size,tail_hash,acked,tail_acked,closed,lost,srv_tail_off,srv_tail_size) SELECT source_id,0,file_id,size,change_time,captured_at,entries,tail_offset,tail_size,tail_hash,acked,1,closed,lost,srv_tail_off,srv_tail_size FROM devsync_gens")
			case "lost current":
				sql("UPDATE devsync_gens SET lost=1")
			case "protected":
				sql("UPDATE devsync_sources SET protected_origin='synthetic'")
			case "bounded":
				bounded = true
			case "resume":
				j.action = resumeUpload
			case "export":
				j.spec.Export = true
			case "store error":
				sql("DROP TABLE devsync_gens")
			}
			tr := &authTransport{Transport: e.client}
			e.sy.tr = tr
			denied := errors.New("fresh authorization required")
			calls := 0
			sc := NewScheduler(e.sy, SchedulerConfig{})
			outcome, err := sc.syncJobTurn(ctx, j, -1, bounded, func(context.Context, SourceSpec) (*CaptureAuthorization, error) { calls++; return nil, denied })
			if scenario == "unchanged" {
				if err != nil || outcome != syncDone || calls != 0 {
					t.Fatalf("outcome=%v err=%v authorization calls=%d", outcome, err, calls)
				}
			} else if !errors.Is(err, denied) || calls != 1 {
				t.Fatalf("err=%v authorization calls=%d", err, calls)
			}
			if tr.has != 0 || tr.flush != 0 {
				t.Fatalf("transport calls: has=%d flush=%d", tr.has, tr.flush)
			}
			// In particular, a metadata mismatch must not update the stored spec
			// before the fresh authorization decision.
			if scenario == "metadata" || scenario == "repository" {
				got := mustSource(t, e, sp)
				if got.Spec != sp {
					t.Fatalf("preauthorization spec mutation: %+v", got.Spec)
				}
			}
		})
	}
}

func TestSchedulerSettledFilesDoNoCaptureWork(t *testing.T) {
	const count = 128
	now := time.Now().Add(time.Hour)
	e := newEnv(t, Config{Now: func() time.Time { return now }, SealAfter: time.Minute}, 1<<20)
	ctx := context.Background()
	specs := make([]SourceSpec, count)
	data := jsonlLines(987, 3, 100)
	for i := range specs {
		sp := e.spec(fmt.Sprintf("settled-%03d.jsonl", i), transcript.StorageJSONLAppend)
		appendFile(t, sp.Path, data)
		if err := e.sy.Sync(ctx, sp); err != nil {
			t.Fatal(err)
		}
		src := mustSource(t, e, sp)
		g, err := e.store.gen(ctx, src.ID, src.Gen)
		if err != nil || g == nil || g.Size == 0 || g.Tail.Size != 0 || !g.done() || src.Watermark.Racy() {
			t.Fatalf("fixture not settled: gen=%+v err=%v", g, err)
		}
		specs[i] = sp
	}
	tr := &authTransport{Transport: e.client}
	e.sy.tr = tr
	before := e.sy.CaptureStats()
	opens, stats, authorizations := 0, 0, 0
	fsprobe.SetHook(func(op fsprobe.Op, _ string) {
		if op == fsprobe.OpOpen {
			opens++
		}
		if op == fsprobe.OpStat {
			stats++
		}
	})
	defer fsprobe.SetHook(nil)
	sc := NewScheduler(e.sy, SchedulerConfig{})
	authorize := func(context.Context, SourceSpec) (*CaptureAuthorization, error) {
		authorizations++
		return nil, errors.New("settled source requested authorization")
	}
	for _, sp := range specs {
		if e.sy.noWork(ctx, sp, int64(len(data)-1)) {
			t.Fatal("partial bound must not qualify")
		}
		outcome, err := sc.syncJobTurn(ctx, &job{spec: sp}, int64(len(data)), true, authorize)
		if err != nil || outcome != syncDone {
			t.Fatalf("settled turn: outcome=%v err=%v", outcome, err)
		}
	}
	if opens != 0 || stats != count || authorizations != 0 || tr.has != 0 || tr.flush != 0 || e.sy.CaptureStats() != before {
		t.Fatalf("settled sweep: opens=%d stats=%d authorizations=%d has=%d flush=%d captures before=%+v after=%+v", opens, stats, authorizations, tr.has, tr.flush, before, e.sy.CaptureStats())
	}
	diagnostics := sc.Diagnostics()
	if diagnostics.SettledTurns != count {
		t.Fatalf("settled diagnostics: %+v", diagnostics)
	}
	for _, op := range diagnostics.Operations {
		want := uint64(0)
		if op.Name == "turn" || op.Name == "no_work_probe" {
			want = count
		}
		if op.Calls != want || op.Completed != want || op.InFlight != 0 {
			t.Fatalf("operation diagnostics: %+v", op)
		}
	}
	// An equal-length overwrite after the settled sweep requires a new lease.
	changed := append([]byte(nil), data...)
	changed[0] ^= 1
	if err := os.WriteFile(specs[0].Path, changed, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := sc.syncJobTurn(ctx, &job{spec: specs[0]}, -1, false, authorize); err == nil || authorizations != 1 {
		t.Fatalf("rewrite: err=%v authorizations=%d", err, authorizations)
	}
}

func TestMetadataOnlyTouchDoesNotStartNewGeneration(t *testing.T) {
	now := time.Now().Add(time.Hour)
	e := newEnv(t, Config{Now: func() time.Time { return now }, SealAfter: time.Minute}, 1<<20)
	ctx := context.Background()
	var lines []string
	for i := range 2000 {
		lines = append(lines, fmt.Sprintf(`{"n":%d,"pad":"%s"}`, i, strings.Repeat("m", 55)))
	}
	body := []byte(strings.Join(lines, "\n") + "\n")
	sp := e.spec("touch.jsonl", transcript.StorageJSONLAppend)
	if err := os.WriteFile(sp.Path, body, 0600); err != nil {
		t.Fatal(err)
	}
	// Backdate past the idle/racy windows so the first sync settles cleanly.
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(sp.Path, old, old); err != nil {
		t.Fatal(err)
	}
	if err := e.sy.Sync(ctx, sp); err != nil {
		t.Fatal(err)
	}
	srcBefore, err := e.store.source(ctx, sp.Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	gBefore, err := e.store.gen(ctx, srcBefore.ID, srcBefore.Gen)
	if err != nil || gBefore == nil || gBefore.Tail.Size != 0 {
		t.Fatalf("expected sealed initial generation: gen=%+v err=%v", gBefore, err)
	}
	if srcBefore.Gen != 0 || srcBefore.Watermark == nil || len(srcBefore.Watermark.HashState) == 0 {
		t.Fatalf("unexpected initial source: gen=%d wm=%+v", srcBefore.Gen, srcBefore.Watermark)
	}
	flushesBefore := e.flushes()

	// Simulate metadata-only touch (chmod + chtimes): updates ctime without changing bytes.
	time.Sleep(30 * time.Millisecond)
	if err := os.Chmod(sp.Path, 0600); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(sp.Path, past, past); err != nil {
		t.Fatal(err)
	}
	afterID, err := transcript.StatIdentity(sp.Path)
	if err != nil {
		t.Fatal(err)
	}
	if afterID.CTime == srcBefore.Watermark.Identity.CTime {
		t.Skip("filesystem did not advance ctime on chmod/chtimes")
	}

	now = time.Now().Add(2 * time.Hour)
	if err := e.sy.Sync(ctx, sp); err != nil {
		t.Fatal(err)
	}
	srcAfter, err := e.store.source(ctx, sp.Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if srcAfter.Gen != 0 {
		t.Fatalf("metadata-only touch created generation %d, want 0", srcAfter.Gen)
	}
	if e.flushes() != flushesBefore {
		t.Fatalf("metadata-only touch uploaded %d flushes, want 0", e.flushes()-flushesBefore)
	}
	if srcAfter.Watermark == nil || srcAfter.Watermark.Identity.CTime != afterID.CTime {
		t.Fatalf("watermark ctime not refreshed: got %v want %v", srcAfter.Watermark, afterID.CTime)
	}
	if !e.sy.noWork(ctx, sp, int64(len(body))) {
		t.Fatal("expected noWork=true after metadata-only touch refreshed watermark past RacyWindow")
	}

	// Real same-size middle-of-file edit must still start a new generation.
	time.Sleep(30 * time.Millisecond)
	mutated := append([]byte(nil), body...)
	mutated[len(mutated)/2] ^= 1
	if err := os.WriteFile(sp.Path, mutated, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(sp.Path, past, past); err != nil {
		t.Fatal(err)
	}
	now = time.Now().Add(3 * time.Hour)
	if err := e.sy.Sync(ctx, sp); err != nil {
		t.Fatal(err)
	}
	srcEdited, err := e.store.source(ctx, sp.Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if srcEdited.Gen != 1 {
		t.Fatalf("same-size byte edit stayed at gen %d, want 1", srcEdited.Gen)
	}
}

func TestSchedulerNoWorkAlreadyVanished(t *testing.T) {
	for _, tc := range []struct {
		name string
		want bool
	}{
		{"vanished_sealed", true},
		{"vanished_with_acked_tail", true},
		{"vanished_never_captured", true},
		{"recreated_on_disk", false},
		{"vanished_tail_unacked", false},
		{"vanished_pending_old_gen", false},
		{"vanished_lost", false},
		{"vanished_protected", false},
		{"vanished_metadata_changed", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Now()
			e := newEnv(t, Config{Now: func() time.Time { return now }, SealAfter: time.Hour}, 1<<20)
			ctx := context.Background()
			sp := e.spec("vanished.jsonl", transcript.StorageJSONLAppend)
			appendFile(t, sp.Path, []byte(`{"n":1}`+"\n"))
			if err := e.sy.Sync(ctx, sp); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(sp.Path); err != nil {
				t.Fatal(err)
			}
			if err := e.sy.Sync(ctx, sp); err != nil {
				t.Fatal(err)
			}
			src := mustSource(t, e, sp)
			if src.Watermark != nil {
				t.Fatalf("expected vanished watermark=nil, got %+v", src.Watermark)
			}
			sql := func(q string, args ...any) {
				t.Helper()
				if _, err := e.store.db.Exec(q, args...); err != nil {
					t.Fatal(err)
				}
			}
			j := &job{spec: sp}
			switch tc.name {
			case "vanished_sealed":
				sql("UPDATE devsync_gens SET tail_size=0")
			case "vanished_with_acked_tail":
				// Already has tail_size > 0 and tail_acked = 1 from SealAfter=time.Hour.
			case "vanished_never_captured":
				sql("DELETE FROM devsync_gens")
				sql("UPDATE devsync_sources SET generation=-1")
			case "recreated_on_disk":
				appendFile(t, sp.Path, []byte(`{"n":2}`+"\n"))
			case "vanished_tail_unacked":
				sql("UPDATE devsync_gens SET tail_acked=0")
			case "vanished_pending_old_gen":
				sql("INSERT INTO devsync_gens (source_id,generation,file_id,size,change_time,captured_at,entries,tail_offset,tail_size,tail_hash,acked,tail_acked,closed,lost,srv_tail_off,srv_tail_size) SELECT source_id,1,file_id,size,change_time,captured_at,entries,tail_offset,tail_size,tail_hash,acked,tail_acked,0,0,srv_tail_off,srv_tail_size FROM devsync_gens")
				sql("UPDATE devsync_gens SET tail_acked=0 WHERE generation=0")
				sql("UPDATE devsync_sources SET generation=1")
			case "vanished_lost":
				sql("UPDATE devsync_gens SET lost=1")
			case "vanished_protected":
				sql("UPDATE devsync_sources SET protected_origin='cowork'")
			case "vanished_metadata_changed":
				j.spec.Parser += "-v2"
			}
			tr := &authTransport{Transport: e.client}
			e.sy.tr = tr
			opens := 0
			fsprobe.SetHook(func(op fsprobe.Op, _ string) {
				if op == fsprobe.OpOpen {
					opens++
				}
			})
			defer fsprobe.SetHook(nil)
			denied := errors.New("fresh authorization required")
			auths := 0
			sc := NewScheduler(e.sy, SchedulerConfig{})
			outcome, err := sc.syncJobTurn(ctx, j, -1, false, func(context.Context, SourceSpec) (*CaptureAuthorization, error) {
				auths++
				return nil, denied
			})
			if tc.want {
				if err != nil || outcome != syncDone || auths != 0 || opens != 0 || tr.has != 0 || tr.flush != 0 {
					t.Fatalf("expected settled vanished turn: outcome=%v err=%v auths=%d opens=%d has=%d flush=%d", outcome, err, auths, opens, tr.has, tr.flush)
				}
			} else if !errors.Is(err, denied) || auths != 1 || tr.has != 0 || tr.flush != 0 {
				t.Fatalf("expected fresh authorization: outcome=%v err=%v auths=%d", outcome, err, auths)
			}
		})
	}
}

func TestSyncerProvisionalStopsAfterVanishAndLost(t *testing.T) {
	now := time.Now()
	e := newEnv(t, Config{Now: func() time.Time { return now }, SealAfter: time.Hour}, 1<<20)
	ctx := context.Background()
	sp := e.spec("provisional.jsonl", transcript.StorageJSONLAppend)
	appendFile(t, sp.Path, []byte(`{"n":1}`+"\n"))
	if err := e.sy.Sync(ctx, sp); err != nil {
		t.Fatal(err)
	}
	if !e.sy.provisional(ctx, sp.Path) {
		t.Fatal("expected live unsealed tail to be provisional")
	}
	// Delete the file and sync so vanishOwned clears watermark while tail_size remains > 0.
	if err := os.Remove(sp.Path); err != nil {
		t.Fatal(err)
	}
	if err := e.sy.Sync(ctx, sp); err != nil {
		t.Fatal(err)
	}
	if e.sy.provisional(ctx, sp.Path) {
		t.Fatal("vanished source with acked tail must not stay provisional")
	}
	// Ensure sealLater arms no timer when tail=false.
	sc := NewScheduler(e.sy, SchedulerConfig{})
	sc.sealLater(&job{spec: sp}, e.sy.provisional(ctx, sp.Path))
	sc.mu.Lock()
	timers := len(sc.seal)
	sc.mu.Unlock()
	if timers != 0 {
		t.Fatalf("expected 0 seal timers for vanished source, got %d", timers)
	}
	// Recreating the file makes it provisional again until lost.
	appendFile(t, sp.Path, []byte(`{"n":2}`+"\n"))
	if err := e.sy.Sync(ctx, sp); err != nil {
		t.Fatal(err)
	}
	if !e.sy.provisional(ctx, sp.Path) {
		t.Fatal("recreated unsealed tail should be provisional")
	}
	if _, err := e.store.db.Exec(`UPDATE devsync_gens SET lost=1`); err != nil {
		t.Fatal(err)
	}
	if e.sy.provisional(ctx, sp.Path) {
		t.Fatal("lost generation must not be provisional")
	}
}
