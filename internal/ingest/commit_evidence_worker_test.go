package ingest

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/flopwire/flopwire/internal/devicesync"
	"github.com/flopwire/flopwire/internal/perfguard"
	"github.com/flopwire/flopwire/internal/transcript"
	"github.com/google/uuid"
)

func workerCommit(t *testing.T, e *env) string {
	t.Helper()
	a := &appendSession{e: e, sy: e.syncer(devicesync.Config{SealAfter: -1}), session: perfguard.ClaudeSession{SessionID: uuid.NewString()}, next: 8}
	path := filepath.Join(t.TempDir(), a.session.SessionID+".jsonl")
	if err := os.WriteFile(path, a.session.Lines(0, 8), 0600); err != nil {
		t.Fatal(err)
	}
	a.spec = devicesync.SourceSpec{Path: path, Agent: transcript.AgentClaude, StorageKind: transcript.StorageJSONLAppend, Parser: "claude@1"}
	if err := a.sy.Sync(e.ctx, a.spec); err != nil {
		t.Fatal(err)
	}
	e.drain()
	if err := e.pool.QueryRow(e.ctx, `SELECT id::text FROM sources WHERE path=$1`, path).Scan(&a.id); err != nil {
		t.Fatal(err)
	}
	lines := a.toolCalls(a.next, 1, 0)
	lines = bytes.ReplaceAll(lines, []byte(`"command":"false"`), []byte(`"command":"git commit -m synthetic"`))
	lines = bytes.ReplaceAll(lines, []byte("exit status 1"), []byte("[main abcdef0] synthetic"))
	a.add(t, lines)
	var conv string
	if err := e.pool.QueryRow(e.ctx, `SELECT id::text FROM conversations WHERE session_id=$1`, a.session.SessionID).Scan(&conv); err != nil {
		t.Fatal(err)
	}
	return conv
}

func TestCommitEvidenceWorkerAutonomousAndCancellation(t *testing.T) {
	e := newEnv(t)
	conv := workerCommit(t, e)
	ctx, cancel := context.WithCancel(e.ctx)
	done := make(chan struct{})
	go func() { defer close(done); (&CommitEvidenceWorker{Pool: e.pool}).Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	deadline := time.Now().Add(5 * time.Second)
	for e.count(`SELECT count(*) FROM commit_evidence WHERE conversation_id=$1`, conv) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("background worker never published evidence")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("worker did not join after cancellation")
	}
}

func TestCommitEvidenceWorkerTimeoutDefersAndProgresses(t *testing.T) {
	e := newEnv(t)
	first, second := workerCommit(t, e), workerCommit(t, e)
	if first > second {
		first, second = second, first
	}
	e.exec(`CREATE FUNCTION slow_evidence() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.conversation_id::text='` + first + `' THEN PERFORM pg_sleep(2); END IF; RETURN NEW; END $$`)
	e.exec(`CREATE TRIGGER slow_evidence BEFORE INSERT ON commit_evidence FOR EACH ROW EXECUTE FUNCTION slow_evidence()`)
	w := &CommitEvidenceWorker{Pool: e.pool, Timeout: 100 * time.Millisecond}
	if worked, err := w.step(e.ctx, false, new(string)); !worked || err == nil {
		t.Fatalf("timeout: worked=%v err=%v", worked, err)
	}
	if e.count(`SELECT count(*) FROM commit_evidence_dirty WHERE conversation_id=$1 AND retry_after>now()`, first) != 1 {
		t.Fatal("timed-out conversation was not deferred")
	}
	if e.count(`SELECT count(*) FROM commit_evidence WHERE conversation_id=$1`, first) != 0 {
		t.Fatal("partial projection published")
	}
	w.Timeout = 2 * time.Second
	if worked, err := w.step(e.ctx, false, new(string)); !worked || err != nil {
		t.Fatalf("progress: worked=%v err=%v", worked, err)
	}
	if e.count(`SELECT count(*) FROM commit_evidence WHERE conversation_id=$1`, second) != 1 {
		t.Fatal("deferred first conversation starved second")
	}
}

func TestCommitEvidenceWorkerCancelsActiveProjection(t *testing.T) {
	e := newEnv(t)
	conv := workerCommit(t, e)
	e.exec(`CREATE FUNCTION sleeping_evidence() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_sleep(10); RETURN NEW; END $$`)
	e.exec(`CREATE TRIGGER sleeping_evidence BEFORE INSERT ON commit_evidence FOR EACH ROW EXECUTE FUNCTION sleeping_evidence()`)
	ctx, cancel := context.WithCancel(e.ctx)
	done := make(chan struct{})
	go func() { defer close(done); (&CommitEvidenceWorker{Pool: e.pool}).Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	deadline := time.Now().Add(5 * time.Second)
	for e.count(`SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event='PgSleep'`) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("projection never reached blocking trigger")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("active projection did not join")
	}
	if e.count(`SELECT count(*) FROM commit_evidence WHERE conversation_id=$1`, conv) != 0 {
		t.Fatal("cancelled projection published partial evidence")
	}
	if e.count(`SELECT count(*) FROM commit_evidence_dirty WHERE conversation_id=$1 AND retry_after IS NULL`, conv) != 1 {
		t.Fatal("shutdown changed durable retry state")
	}
}

func TestCommitEvidenceWorkerSkipsLockedConversation(t *testing.T) {
	e := newEnv(t)
	first, second := workerCommit(t, e), workerCommit(t, e)
	if first > second {
		first, second = second, first
	}
	tx, err := e.pool.Begin(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(e.ctx)
	if _, err = tx.Exec(e.ctx, `SELECT id FROM conversations WHERE id=$1 FOR UPDATE`, first); err != nil {
		t.Fatal(err)
	}
	if worked, err := (&CommitEvidenceWorker{Pool: e.pool}).step(e.ctx, false, new(string)); !worked || err != nil {
		t.Fatalf("worked=%v err=%v", worked, err)
	}
	if e.count(`SELECT count(*) FROM commit_evidence WHERE conversation_id=$1`, second) != 1 {
		t.Fatal("locked conversation blocked independent work")
	}
}

func TestCommitEvidenceWorkerRecentAndFairSelections(t *testing.T) {
	e := newEnv(t)
	old, recent := workerCommit(t, e), workerCommit(t, e)
	if old > recent {
		old, recent = recent, old
	}
	e.exec(`UPDATE source_parse_state SET parsed_at=now()-interval '1 day' WHERE source_id=(SELECT source_id FROM conversations WHERE id=$1)`, old)
	e.exec(`UPDATE source_parse_state SET parsed_at=now() WHERE source_id=(SELECT source_id FROM conversations WHERE id=$1)`, recent)
	w := &CommitEvidenceWorker{Pool: e.pool}
	if _, err := w.step(e.ctx, true, new(string)); err != nil {
		t.Fatal(err)
	}
	if e.count(`SELECT count(*) FROM commit_evidence WHERE conversation_id=$1`, recent) != 1 {
		t.Fatal("recent work was not prioritized")
	}
	// A hot source becomes dirty again before the next turn.
	e.exec(`UPDATE messages SET text=text||' ' WHERE conversation_id=$1 AND kind='tool_result'`, recent)
	if _, err := w.step(e.ctx, false, new(string)); err != nil {
		t.Fatal(err)
	}
	if e.count(`SELECT count(*) FROM commit_evidence WHERE conversation_id=$1`, old) != 1 {
		t.Fatal("hot recent source starved historical work")
	}
}

func TestCommitEvidenceWorkerHotFailureCannotPinHistory(t *testing.T) {
	e := newEnv(t)
	ids := []string{workerCommit(t, e), workerCommit(t, e), workerCommit(t, e)}
	sort.Strings(ids)
	first, second, third := ids[0], ids[1], ids[2]
	e.exec(`CREATE FUNCTION failing_evidence() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.conversation_id::text='` + first + `' THEN RAISE EXCEPTION 'synthetic projection failure'; END IF; RETURN NEW; END $$`)
	e.exec(`CREATE TRIGGER failing_evidence BEFORE INSERT ON commit_evidence FOR EACH ROW EXECUTE FUNCTION failing_evidence()`)
	e.exec(`UPDATE source_parse_state SET parsed_at=now()+interval '1 day' WHERE source_id=(SELECT source_id FROM conversations WHERE id=$1)`, first)
	w := &CommitEvidenceWorker{Pool: e.pool}
	after := ""
	if worked, err := w.step(e.ctx, false, &after); !worked || err == nil {
		t.Fatalf("initial failure worked=%v err=%v", worked, err)
	}
	mutate := func() {
		e.exec(`UPDATE messages SET text=text||' ' WHERE conversation_id=$1 AND kind='tool_result'`, first)
	}
	mutate() // The durable trigger clears retry_after and advances revision.
	if _, err := w.step(e.ctx, false, &after); err != nil {
		t.Fatal(err)
	}
	if e.count(`SELECT count(*) FROM commit_evidence WHERE conversation_id=$1`, second) != 1 {
		t.Fatal("hot low UUID pinned historical selection")
	}
	mutate()
	if worked, err := w.step(e.ctx, true, &after); !worked || err == nil {
		t.Fatalf("recent failure worked=%v err=%v", worked, err)
	}
	mutate()
	if _, err := w.step(e.ctx, false, &after); err != nil {
		t.Fatal(err)
	}
	if e.count(`SELECT count(*) FROM commit_evidence WHERE conversation_id=$1`, third) != 1 {
		t.Fatal("recent failure reset historical progress")
	}
	mutate()
	if worked, err := w.step(e.ctx, false, &after); !worked || err == nil || after != first {
		t.Fatalf("historical wrap worked=%v err=%v bookmark=%s", worked, err, after)
	}
}

// A slow projection of a conversation that stays dirty waits, and other
// conversations proceed. The durable retry_after cannot do this: every new
// message clears it.
func TestCommitEvidenceWorkerPacesSlowLiveConversation(t *testing.T) {
	e := newEnv(t)
	slow := workerCommit(t, e)
	e.exec(`CREATE FUNCTION slow_live() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.conversation_id::text='` + slow + `' THEN PERFORM pg_sleep(0.3); END IF; RETURN NEW; END $$`)
	e.exec(`CREATE TRIGGER slow_live BEFORE INSERT ON commit_evidence FOR EACH ROW EXECUTE FUNCTION slow_live()`)
	w := &CommitEvidenceWorker{Pool: e.pool}
	if worked, err := w.step(e.ctx, true, new(string)); !worked || err != nil {
		t.Fatalf("first projection: worked=%v err=%v", worked, err)
	}
	e.exec(`INSERT INTO messages(id,conversation_id,source_id,ordinal,kind,ts,text,text_len,content_sha,source_generation,parser)
		SELECT gen_random_uuid(),conversation_id,source_id,ordinal+1000,'user',ts,'next',4,content_sha,source_generation,parser
		FROM messages WHERE conversation_id=$1 LIMIT 1`, slow)
	if e.count(`SELECT count(*) FROM commit_evidence_dirty WHERE conversation_id=$1 AND retry_after IS NULL`, slow) != 1 {
		t.Fatal("the new message did not make the conversation dirty")
	}
	for _, recent := range []bool{true, false} {
		if worked, err := w.step(e.ctx, recent, new(string)); worked || err != nil {
			t.Fatalf("paced conversation projected again (recent=%v): worked=%v err=%v", recent, worked, err)
		}
	}
	other := workerCommit(t, e)
	if worked, err := w.step(e.ctx, true, new(string)); !worked || err != nil {
		t.Fatalf("other work: worked=%v err=%v", worked, err)
	}
	if e.count(`SELECT count(*) FROM commit_evidence WHERE conversation_id=$1`, other) != 1 {
		t.Fatal("a paced conversation held up another")
	}
	// The wait ends and the pending change is projected.
	p := w.paced[slow]
	p.until = time.Now().Add(-time.Millisecond)
	w.paced[slow] = p
	if worked, err := w.step(e.ctx, true, new(string)); !worked || err != nil {
		t.Fatalf("after the wait: worked=%v err=%v", worked, err)
	}
	if e.count(`SELECT count(*) FROM commit_evidence_dirty WHERE conversation_id=$1`, slow) != 0 {
		t.Fatal("the pending change was not projected after the wait")
	}
	// A rewrite deletes the evidence. The next projection waits less, but
	// still waits: rewrites can follow each other as fast as messages.
	e.exec(`UPDATE messages SET text=text||' ' WHERE conversation_id=$1 AND kind='tool_result'`, slow)
	if e.count(`SELECT count(*) FROM commit_evidence WHERE conversation_id=$1`, slow) != 0 {
		t.Fatal("the rewrite kept the evidence")
	}
	if worked, err := w.step(e.ctx, true, new(string)); worked || err != nil {
		t.Fatalf("lost evidence did not wait: worked=%v err=%v", worked, err)
	}
	p = w.paced[slow]
	p.lost = time.Now().Add(-time.Millisecond)
	w.paced[slow] = p
	if ids, _ := w.waiting(time.Now()); len(ids) != 1 {
		t.Fatalf("waiting=%v", ids)
	}
	if worked, err := w.step(e.ctx, true, new(string)); !worked || err != nil {
		t.Fatalf("lost evidence: worked=%v err=%v", worked, err)
	}
	if e.count(`SELECT count(*) FROM commit_evidence WHERE conversation_id=$1`, slow) != 1 {
		t.Fatal("lost evidence was not projected after the shorter wait")
	}
}

// A conversation that needs longer than the base timeout completes on a
// later attempt.
func TestCommitEvidenceWorkerTimeoutGrows(t *testing.T) {
	e := newEnv(t)
	conv := workerCommit(t, e)
	e.exec(`CREATE FUNCTION slow_once() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_sleep(0.6); RETURN NEW; END $$`)
	e.exec(`CREATE TRIGGER slow_once BEFORE INSERT ON commit_evidence FOR EACH ROW EXECUTE FUNCTION slow_once()`)
	w := &CommitEvidenceWorker{Pool: e.pool, Timeout: 400 * time.Millisecond}
	if worked, err := w.step(e.ctx, true, new(string)); !worked || err == nil {
		t.Fatalf("base timeout: worked=%v err=%v", worked, err)
	}
	p := w.paced[conv]
	if p.timeouts != 1 || time.Until(p.until) < 5*time.Second {
		t.Fatalf("pace after a timeout: %+v", p)
	}
	p.until = time.Now().Add(-time.Millisecond)
	w.paced[conv] = p
	e.exec(`UPDATE commit_evidence_dirty SET retry_after=NULL`)
	if worked, err := w.step(e.ctx, true, new(string)); !worked || err != nil {
		t.Fatalf("grown timeout: worked=%v err=%v", worked, err)
	}
	if e.count(`SELECT count(*) FROM commit_evidence WHERE conversation_id=$1`, conv) != 1 {
		t.Fatal("evidence was not published")
	}
}

func TestCommitEvidencePace(t *testing.T) {
	now := time.Now()
	w := &CommitEvidenceWorker{}
	w.pace("a", now, evidencePaceFloor-1, true, nil)
	if len(w.paced) != 0 {
		t.Fatal("a fast projection waits")
	}
	for i, want := range []time.Duration{40 * time.Second, 80 * time.Second, 160 * time.Second} {
		w.pace("a", now, 2*time.Second, false, context.DeadlineExceeded)
		if got := w.paced["a"].until.Sub(now); got != want {
			t.Fatalf("timeout %d waits %v, want %v", i+1, got, want)
		}
	}
	for range 40 {
		w.pace("a", now, 4*time.Second, false, context.DeadlineExceeded)
	}
	if p := w.paced["a"]; p.until.Sub(now) != evidencePaceMax || p.limit != 4*time.Second {
		t.Fatalf("growth is not bounded: %+v", p)
	}
	// The limit that worked stays, through other errors and a long backlog.
	w.pace("a", now, 3*time.Second, true, nil)
	if p := w.paced["a"]; p.timeouts != 0 || p.limit != 4*time.Second || p.until.Sub(now) != time.Minute || p.lost.Sub(now) != 12*time.Second {
		t.Fatalf("after a success: %+v", p)
	}
	w.pace("a", now, time.Millisecond, false, errors.New("moved"))
	w.waiting(now.Add(24 * time.Hour))
	if p := w.paced["a"]; p.limit != 4*time.Second || !p.evidence {
		t.Fatalf("the limit was forgotten: %+v", p)
	}
	w.pace("a", now, 900*time.Millisecond, true, nil)
	if p := w.paced["a"]; p.limit != 0 {
		t.Fatalf("a fast run kept the raised limit: %+v", p)
	}
	w.waiting(now.Add(18*time.Second + evidencePaceMax + 1))
	if len(w.paced) != 0 {
		t.Fatal("an old pace is kept forever")
	}
}
