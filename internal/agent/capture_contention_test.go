package agent

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flopwire/flopwire/internal/devicesync"
	"github.com/flopwire/flopwire/internal/localindex"
	"github.com/flopwire/flopwire/internal/pathpolicy"
	"github.com/flopwire/flopwire/internal/transcript"
)

func TestAuthorizeCaptureOrdinaryDoesNotBlockOnCaptureScopeReader(t *testing.T) {
	a, path := captureRefreshFixture(t, 4)
	for _, collector := range []transcript.Agent{
		transcript.AgentClaude,
		transcript.AgentCodex,
		transcript.AgentDevin,
		transcript.AgentOpencode,
	} {
		t.Run(string(collector), func(t *testing.T) {
			a.captureScopeMu.RLock()
			done := make(chan error, 1)
			go func() {
				auth, err := a.authorizeCapture(ctx, devicesync.SourceSpec{Path: path, Agent: collector, SessionKey: "ordinary"})
				if err != nil || auth != nil {
					done <- fmt.Errorf("auth=%+v err=%v", auth, err)
					return
				}
				done <- nil
			}()
			select {
			case err := <-done:
				if err != nil {
					a.captureScopeMu.RUnlock()
					t.Fatal(err)
				}
			case <-time.After(2 * time.Second):
				a.captureScopeMu.RUnlock()
				t.Fatalf("ordinary %s authorizeCapture blocked on captureScopeMu.RLock", collector)
			}
			// Verify no exclusive writer queued behind the reader.
			if !a.captureScopeMu.TryRLock() {
				a.captureScopeMu.RUnlock()
				t.Fatal("captureScopeMu blocked subsequent RLock after ordinary authorizeCapture")
			}
			a.captureScopeMu.RUnlock()
			a.captureScopeMu.RUnlock()
		})
	}
}

func TestRefreshCoworkNoopSkipsCaptureScopeLock(t *testing.T) {
	f := newCoworkFixture(t)
	coworkMetadata(t, f, []string{"/host/public"}, nil, nil)
	f.a.refreshCowork(ctx)

	// Unchanged metadata must not block on an in-flight captureScopeMu reader.
	f.a.captureScopeMu.RLock()
	done := make(chan struct{})
	go func() {
		f.a.refreshCowork(ctx)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		f.a.captureScopeMu.RUnlock()
		t.Fatal("unchanged refreshCowork blocked on captureScopeMu.RLock")
	}
	f.a.captureScopeMu.RUnlock()

	// Changed/new Cowork metadata must still wait for captureScopeMu.RLock.
	secondMeta := filepath.Join(f.cfg.CoworkRoot, "account", "workspace", "local_second.json")
	if err := os.MkdirAll(filepath.Dir(secondMeta), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secondMeta, []byte(`{"sessionId":"local_second","cliSessionId":"22222222-3333-4444-5555-666666666666","userSelectedFolders":["/host/second"]}`), 0600); err != nil {
		t.Fatal(err)
	}
	f.a.captureScopeMu.RLock()
	changedDone := make(chan struct{})
	go func() {
		f.a.refreshCowork(ctx)
		close(changedDone)
	}()
	select {
	case <-changedDone:
		f.a.captureScopeMu.RUnlock()
		t.Fatal("changed refreshCowork bypassed captureScopeMu.RLock")
	case <-time.After(50 * time.Millisecond):
	}
	f.a.captureScopeMu.RUnlock()
	select {
	case <-changedDone:
	case <-time.After(5 * time.Second):
		t.Fatal("changed refreshCowork did not finish after releasing captureScopeMu")
	}
}

func TestRecoverScanDoesNotHoldCaptureScopeLock(t *testing.T) {
	f := newFixture(t, "-")
	f.once()

	// No-op recovery (len(due) == 0) must not block on captureScopeMu.RLock.
	f.a.captureScopeMu.RLock()
	done := make(chan bool, 1)
	go func() {
		done <- f.a.recoverAndEnforce(ctx)
	}()
	select {
	case changed := <-done:
		if changed {
			f.a.captureScopeMu.RUnlock()
			t.Fatal("unexpected recovery change on empty due set")
		}
	case <-time.After(2 * time.Second):
		f.a.captureScopeMu.RUnlock()
		t.Fatal("no-op recoverAndEnforce blocked on captureScopeMu.RLock")
	}
	f.a.captureScopeMu.RUnlock()

	// Direct recoverScan with a due placement must succeed while captureScopeMu.RLock is held.
	key := placeKey{transcript.AgentClaude, "gone-session"}
	f.a.mu.Lock()
	f.a.places[key] = placed{
		pl:  pathpolicy.Placement{Cwd: "/nonexistent/deleted-worktree"},
		how: localindex.PlacedByCwd,
	}
	f.a.mu.Unlock()
	f.a.captureScopeMu.RLock()
	planDone := make(chan recoverPlan, 1)
	go func() {
		planDone <- f.a.recoverScan(context.Background())
	}()
	select {
	case plan := <-planDone:
		if len(plan.updates) != 1 {
			f.a.captureScopeMu.RUnlock()
			t.Fatalf("expected 1 due recovery update, got %d", len(plan.updates))
		}
	case <-time.After(2 * time.Second):
		f.a.captureScopeMu.RUnlock()
		t.Fatal("recoverScan blocked on captureScopeMu.RLock")
	}
	f.a.captureScopeMu.RUnlock()
}

func TestMetadataOnlyTouchSkipsRewrite(t *testing.T) {
	f := newFixture(t, "-")
	dir := filepath.Join(f.cfg.ClaudeProjects, "-tmp-touch")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	var recs []string
	for i := range 2000 {
		recs = append(recs, fmt.Sprintf(`{"type":"user","uuid":"u-%d","timestamp":"2026-01-01T00:00:00Z","cwd":"/tmp/touch","message":{"role":"user","content":"hello %d %s"}}`, i, i, strings.Repeat("x", 50)))
	}
	body := []byte(strings.Join(recs, "\n") + "\n")
	p := filepath.Join(dir, "touch-session.jsonl")
	if err := os.WriteFile(p, body, 0600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	f.once()
	st1, err := f.store.SourcesByPath(ctx, p)
	if err != nil || len(st1) != 1 {
		t.Fatalf("source lookup: %v %v", st1, err)
	}
	if st1[0].Generation != 1 {
		t.Fatalf("initial generation = %d, want 1", st1[0].Generation)
	}
	rewritesBefore := f.a.Stats().Rewrites.Load()

	// Simulate chmod + chtimes (hourly utimes / xattr metadata touch).
	time.Sleep(30 * time.Millisecond)
	if err := os.Chmod(p, 0600); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(p, past, past); err != nil {
		t.Fatal(err)
	}
	afterID, err := transcript.StatIdentity(p)
	if err != nil {
		t.Fatal(err)
	}
	if afterID.CTime == st1[0].Watermark.Identity.CTime {
		t.Skip("filesystem did not advance ctime on chmod/chtimes")
	}
	f.once()
	st2, err := f.store.SourcesByPath(ctx, p)
	if err != nil || len(st2) != 1 {
		t.Fatalf("source lookup after touch: %v %v", st2, err)
	}
	if st2[0].Generation != 1 || f.a.Stats().Rewrites.Load() != rewritesBefore {
		t.Fatalf("metadata-only touch triggered rewrite: gen=%d rewrites=%d->%d", st2[0].Generation, rewritesBefore, f.a.Stats().Rewrites.Load())
	}

	// Same-size middle-of-file edit outside head and anchor must still rewrite.
	time.Sleep(30 * time.Millisecond)
	mid := len(body) / 2
	idx := bytes.IndexByte(body[mid:], 'x')
	if idx < 0 {
		t.Fatal("fixture missing replaceable padding byte")
	}
	mutated := bytes.Clone(body)
	mutated[mid+idx] = 'Z'
	if err := os.WriteFile(p, mutated, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, past, past); err != nil {
		t.Fatal(err)
	}
	f.once()
	st3, err := f.store.SourcesByPath(ctx, p)
	if err != nil || len(st3) != 1 {
		t.Fatalf("source lookup after edit: %v %v", st3, err)
	}
	if st3[0].Generation != 2 || f.a.Stats().Rewrites.Load() != rewritesBefore+1 {
		t.Fatalf("same-size middle edit did not rewrite: gen=%d rewrites=%d->%d", st3[0].Generation, rewritesBefore, f.a.Stats().Rewrites.Load())
	}
}
