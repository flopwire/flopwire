package devicebus

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flopwire/flopwire/internal/busproto"
	"github.com/flopwire/flopwire/internal/client"
)

func TestWakeIsExplicitBatchedAndNeverAutomaticallyRetried(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "submitted", true: "failed"}[fail], func(t *testing.T) {
			lb := newLocalBus(t)
			var mu sync.Mutex
			calls := 0
			lb.SetWaker(func(s Session) bool { return s.Agent == "claude" }, func(_ context.Context, s Session, text string) error {
				mu.Lock()
				defer mu.Unlock()
				calls++
				if s.SessionID != "bbbb3333" || text == "" {
					t.Errorf("wrong native input: %+v %q", s, text)
				}
				if fail {
					return errors.New("ambiguous transport failure")
				}
				return nil
			})
			lb.advance(time.Second)
			if _, err := lb.send(t, "aaaa1111", "bbbb", "ordinary"); err != nil {
				t.Fatal(err)
			}
			if err := lb.wakePending(ctx); err != nil {
				t.Fatal(err)
			}
			if calls != 0 {
				t.Fatal("ordinary send woke a session")
			}
			for _, body := range []string{"first", "second"} {
				r, err := lb.send(t, "aaaa1111", "bbbb", body, func(r *busproto.SendRequest) { r.Wake = true })
				if err != nil || !r.WakeRequested || !r.To.WakeSupported {
					t.Fatalf("wake receipt: %+v %v", r, err)
				}
			}
			if err := lb.wakePending(ctx); err != nil {
				t.Fatal(err)
			}
			if calls != 1 {
				t.Fatalf("batch submitted %d native inputs", calls)
			}
			if err := lb.wakePending(ctx); err != nil {
				t.Fatal(err)
			}
			if calls != 1 {
				t.Fatal("wake was retried")
			}
			var n int
			if err := lb.st.db.QueryRow(`SELECT count(*) FROM devbus_wakes WHERE outcome=?`, map[bool]string{false: "submitted", true: "failed"}[fail]).Scan(&n); err != nil || n != 2 {
				t.Fatalf("durable wake attempts: %d %v", n, err)
			}
			// A new process opening the same inbox must not repeat a wake.
			var seq int
			var name, path string
			if err := lb.st.db.QueryRow(`PRAGMA database_list`).Scan(&seq, &name, &path); err != nil {
				t.Fatal(err)
			}
			reopened, err := Open(path, lb.cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			if err := reopened.wakePending(ctx); err != nil {
				t.Fatal(err)
			}
			if calls != 1 {
				t.Fatal("restart repeated wake")
			}
			// Hook delivery still owns the messages, including after transport failure.
			if messages, _ := deliver(lb.Bus, "bbbb3333", "", Limit{}); len(messages) != 3 {
				t.Fatalf("lost messages: %+v", messages)
			}
		})
	}
}

func TestWakeRejectsUnsupportedTargetsWithoutSending(t *testing.T) {
	lb := newLocalBus(t)
	for _, to := range []string{"bbbb", "@gary"} {
		if _, err := lb.send(t, "aaaa1111", to, "wake", func(r *busproto.SendRequest) { r.Wake = true }); err == nil {
			t.Fatalf("accepted unsupported target %s", to)
		}
	}
	var n int
	if err := lb.st.db.QueryRow(`SELECT count(*) FROM devbus_messages`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("failed wake stored a message: %d %v", n, err)
	}
}

func TestWakeSkipsEndedRecipient(t *testing.T) {
	lb := newLocalBus(t)
	calls := 0
	lb.SetWaker(func(Session) bool { return true }, func(context.Context, Session, string) error { calls++; return nil })
	lb.advance(time.Second)
	if _, err := lb.send(t, "aaaa1111", "bbbb", "wake", func(r *busproto.SendRequest) { r.Wake = true }); err != nil {
		t.Fatal(err)
	}
	lb.p.set(sess("aaaa1111", "claude", "/src/api", true))
	lb.advance(time.Second)
	if err := lb.wakePending(ctx); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatal("ended session was woken")
	}
}

func TestWakeWorkerStartsNativeInputFromQueuedRequest(t *testing.T) {
	lb := newLocalBus(t)
	called := make(chan struct{}, 1)
	lb.SetWaker(func(Session) bool { return true }, func(context.Context, Session, string) error { called <- struct{}{}; return nil })
	lb.cfg.PresenceEvery = 5 * time.Millisecond
	lb.advance(time.Second)
	runCtx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- lb.Run(runCtx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	if _, err := lb.send(t, "aaaa1111", "bbbb", "scheduled wake", func(r *busproto.SendRequest) { r.Wake = true }); err != nil {
		t.Fatal(err)
	}
	select {
	case <-called:
	case <-time.After(3 * time.Second):
		t.Fatal("queued wake did not reach native input worker")
	}
}

func TestWakeDefersBusyCodexUntilIdleOrHookDelivery(t *testing.T) {
	t.Run("hook_delivers_while_busy", func(t *testing.T) {
		lb := newLocalBus(t)
		var calls atomic.Int32
		lb.SetWaker(func(s Session) bool { return s.Agent == "codex" }, func(context.Context, Session, string) error {
			calls.Add(1)
			return nil
		})
		lb.p.set(sess("aaaa1111", "claude", "/src/api", true), sess("aaaa2222", "codex", "/src/api", true))
		lb.advance(time.Second)

		if _, err := lb.send(t, "aaaa1111", "aaaa2222", "while-busy", func(r *busproto.SendRequest) { r.Wake = true }); err != nil {
			t.Fatal(err)
		}
		if err := lb.wakePending(ctx); err != nil {
			t.Fatal(err)
		}
		if calls.Load() != 0 {
			t.Fatalf("woke busy codex session (%d calls)", calls.Load())
		}
		var wakeRows int
		if err := lb.st.db.QueryRow(`SELECT count(*) FROM devbus_wakes`).Scan(&wakeRows); err != nil || wakeRows != 0 {
			t.Fatalf("devbus_wakes = %d, want 0 (err=%v)", wakeRows, err)
		}

		// Mid-turn hook delivers the message while Codex is still busy.
		if msgs, _ := deliver(lb.Bus, "aaaa2222", "", Limit{}); len(msgs) != 1 {
			t.Fatalf("hook delivered %d messages, want 1", len(msgs))
		}
		lb.p.set(sess("aaaa1111", "claude", "/src/api", true), sess("aaaa2222", "codex", "/src/api", false))
		lb.advance(time.Second)
		if err := lb.wakePending(ctx); err != nil {
			t.Fatal(err)
		}
		if calls.Load() != 0 {
			t.Fatalf("redundant wake fired after hook delivery (%d calls)", calls.Load())
		}
	})

	t.Run("idle_after_missed_hook_still_wakes", func(t *testing.T) {
		lb := newLocalBus(t)
		var calls atomic.Int32
		lb.SetWaker(func(s Session) bool { return s.Agent == "codex" }, func(context.Context, Session, string) error {
			calls.Add(1)
			return nil
		})
		lb.p.set(sess("aaaa1111", "claude", "/src/api", true), sess("aaaa2222", "codex", "/src/api", true))
		lb.advance(time.Second)

		if _, err := lb.send(t, "aaaa1111", "aaaa2222", "needs-wake", func(r *busproto.SendRequest) { r.Wake = true }); err != nil {
			t.Fatal(err)
		}
		if err := lb.wakePending(ctx); err != nil {
			t.Fatal(err)
		}
		if calls.Load() != 0 {
			t.Fatalf("woke busy codex session (%d calls)", calls.Load())
		}
		var wakeRows int
		if err := lb.st.db.QueryRow(`SELECT count(*) FROM devbus_wakes`).Scan(&wakeRows); err != nil || wakeRows != 0 {
			t.Fatalf("devbus_wakes = %d, want 0 (err=%v)", wakeRows, err)
		}

		// Turn completes without hook delivery; next tick sees idle and wakes once.
		lb.p.set(sess("aaaa1111", "claude", "/src/api", true), sess("aaaa2222", "codex", "/src/api", false))
		lb.advance(time.Second)
		if err := lb.wakePending(ctx); err != nil {
			t.Fatal(err)
		}
		if calls.Load() != 1 {
			t.Fatalf("expected 1 wake after becoming idle, got %d", calls.Load())
		}
		var outcome string
		if err := lb.st.db.QueryRow(`SELECT outcome FROM devbus_wakes`).Scan(&outcome); err != nil || outcome != "submitted" {
			t.Fatalf("devbus_wakes outcome = %q, err = %v", outcome, err)
		}
	})

	t.Run("busy_claude_wakes_immediately", func(t *testing.T) {
		lb := newLocalBus(t)
		var calls atomic.Int32
		lb.SetWaker(func(s Session) bool { return s.Agent == "claude" }, func(context.Context, Session, string) error {
			calls.Add(1)
			return nil
		})
		lb.p.set(sess("aaaa1111", "claude", "/src/api", true), sess("bbbb3333", "claude", "/src/web", true))
		lb.advance(time.Second)

		if _, err := lb.send(t, "aaaa1111", "bbbb3333", "wake-busy-claude", func(r *busproto.SendRequest) { r.Wake = true }); err != nil {
			t.Fatal(err)
		}
		if err := lb.wakePending(ctx); err != nil {
			t.Fatal(err)
		}
		if calls.Load() != 1 {
			t.Fatalf("busy claude wake calls = %d, want 1", calls.Load())
		}
	})

	t.Run("busy_codex_wakes_after_cap", func(t *testing.T) {
		lb := newLocalBus(t)
		var calls atomic.Int32
		lb.SetWaker(func(s Session) bool { return s.Agent == "codex" }, func(context.Context, Session, string) error {
			calls.Add(1)
			return nil
		})
		lb.p.set(sess("aaaa1111", "claude", "/src/api", true), sess("aaaa2222", "codex", "/src/api", true))
		lb.advance(time.Second)

		if _, err := lb.send(t, "aaaa1111", "aaaa2222", "stuck-busy", func(r *busproto.SendRequest) { r.Wake = true }); err != nil {
			t.Fatal(err)
		}
		lb.advance(codexBusyWakeCap - time.Second)
		if err := lb.wakePending(ctx); err != nil {
			t.Fatal(err)
		}
		if calls.Load() != 0 {
			t.Fatalf("woke before codexBusyWakeCap (%d calls)", calls.Load())
		}

		lb.advance(2 * time.Second)
		if err := lb.wakePending(ctx); err != nil {
			t.Fatal(err)
		}
		if calls.Load() != 1 {
			t.Fatalf("expected 1 wake after codexBusyWakeCap, got %d", calls.Load())
		}
	})
}

func TestSessionsCoalescesConcurrentPresenceCalls(t *testing.T) {
	t.Run("coalesces_concurrent_callers", func(t *testing.T) {
		lb := newLocalBus(t)
		entered := make(chan struct{})
		release := make(chan struct{})
		var curConc, maxConc, total atomic.Int32

		lb.SetSources(func(context.Context) ([]Session, error) {
			n := curConc.Add(1)
			for {
				prev := maxConc.Load()
				if n <= prev || maxConc.CompareAndSwap(prev, n) {
					break
				}
			}
			if total.Add(1) == 1 {
				close(entered)
				<-release
			}
			curConc.Add(-1)
			return []Session{sess("aaaa1111", "claude", "/src/api", false)}, nil
		}, nil)
		lb.advance(2 * time.Second)

		const callers = 6
		var wg sync.WaitGroup
		results := make([][]Session, callers)
		errs := make([]error, callers)
		for i := range callers {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				results[idx], errs[idx] = lb.sessions(ctx)
			}(i)
		}
		<-entered
		close(release)
		wg.Wait()

		if maxConc.Load() != 1 || total.Load() != 1 {
			t.Fatalf("Presence concurrency=%d total=%d, want 1 and 1", maxConc.Load(), total.Load())
		}
		for i := range callers {
			if errs[i] != nil || len(results[i]) != 1 || results[i][0].SessionID != "aaaa1111" {
				t.Fatalf("caller %d got (%+v, %v)", i, results[i], errs[i])
			}
		}
	})

	t.Run("end_during_inflight_skips_stale_cache", func(t *testing.T) {
		lb := newLocalBus(t)
		entered := make(chan struct{})
		release := make(chan struct{})
		var total atomic.Int32

		lb.SetSources(func(context.Context) ([]Session, error) {
			if total.Add(1) == 1 {
				close(entered)
				<-release
			}
			return []Session{sess("aaaa1111", "claude", "/src/api", false)}, nil
		}, nil)
		lb.advance(2 * time.Second)

		done := make(chan error, 1)
		go func() {
			_, err := lb.sessions(ctx)
			done <- err
		}()
		<-entered
		if err := lb.End(ctx, Ref{Agent: "claude", Session: "aaaa1111"}, lb.cfg.Now()); err != nil {
			t.Fatal(err)
		}
		close(release)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if _, err := lb.sessions(ctx); err != nil {
			t.Fatal(err)
		}
		if total.Load() != 2 {
			t.Fatalf("End() while in-flight did not invalidate presence cache (calls=%d, want 2)", total.Load())
		}
	})

	t.Run("may_await_report_invalidates_inflight", func(t *testing.T) {
		lb := newLocalBus(t)
		entered := make(chan struct{})
		release := make(chan struct{})
		var total atomic.Int32

		lb.SetSources(func(context.Context) ([]Session, error) {
			if total.Add(1) == 1 {
				close(entered)
				<-release
				return []Session{sess("old-sess", "codex", "/src/api", false)}, nil
			}
			return []Session{sess("new-sess", "codex", "/src/api", false)}, nil
		}, nil)
		lb.advance(2 * time.Second)

		staleDone := make(chan []Session, 1)
		go func() {
			all, _ := lb.sessions(ctx)
			staleDone <- all
		}()
		<-entered

		awaitDone := make(chan bool, 1)
		go func() {
			awaitDone <- lb.mayAwaitReport(ctx, "new-sess", "codex")
		}()
		// Wait until mayAwaitReport invalidates presenceGen before releasing the stale probe.
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			lb.Bus.mu.Lock()
			gen := lb.Bus.presenceGen
			lb.Bus.mu.Unlock()
			if gen > 1 {
				break
			}
			time.Sleep(time.Millisecond)
		}
		close(release)
		if !<-awaitDone {
			t.Fatal("mayAwaitReport joined stale in-flight probe instead of running a fresh one")
		}
		<-staleDone
		if total.Load() != 2 {
			t.Fatalf("expected 2 presence calls, got %d", total.Load())
		}
	})

	t.Run("leader_cancel_hands_off_to_waiter", func(t *testing.T) {
		lb := newLocalBus(t)
		entered := make(chan struct{})
		var total atomic.Int32

		lb.SetSources(func(callCtx context.Context) ([]Session, error) {
			if total.Add(1) == 1 {
				close(entered)
				<-callCtx.Done()
				return nil, callCtx.Err()
			}
			return []Session{sess("fresh", "codex", "/src/api", false)}, nil
		}, nil)
		lb.advance(2 * time.Second)

		leaderCtx, cancelLeader := context.WithCancel(ctx)
		leaderDone := make(chan error, 1)
		go func() {
			_, err := lb.sessions(leaderCtx)
			leaderDone <- err
		}()
		<-entered

		type result struct {
			all []Session
			err error
		}
		waiterDone := make(chan result, 1)
		go func() {
			all, err := lb.sessions(ctx)
			waiterDone <- result{all, err}
		}()
		time.Sleep(5 * time.Millisecond)
		cancelLeader()

		if err := <-leaderDone; !errors.Is(err, context.Canceled) {
			t.Fatalf("leader err = %v, want context.Canceled", err)
		}
		got := <-waiterDone
		if got.err != nil || len(got.all) != 1 || got.all[0].SessionID != "fresh" {
			t.Fatalf("waiter got (%+v, %v), want fresh session", got.all, got.err)
		}
		if total.Load() != 2 {
			t.Fatalf("expected 2 presence calls, got %d", total.Load())
		}
	})

	t.Run("waiter_cancel_returns_ctx_err", func(t *testing.T) {
		lb := newLocalBus(t)
		entered := make(chan struct{})
		release := make(chan struct{})

		lb.SetSources(func(callCtx context.Context) ([]Session, error) {
			close(entered)
			select {
			case <-release:
				return []Session{sess("leader-ok", "codex", "/src/api", false)}, nil
			case <-callCtx.Done():
				return nil, callCtx.Err()
			}
		}, nil)
		lb.advance(2 * time.Second)

		type result struct {
			all []Session
			err error
		}
		leaderDone := make(chan result, 1)
		go func() {
			all, err := lb.sessions(ctx)
			leaderDone <- result{all, err}
		}()
		<-entered

		waiterCtx, cancelWaiter := context.WithCancel(ctx)
		waiterDone := make(chan error, 1)
		go func() {
			_, err := lb.sessions(waiterCtx)
			waiterDone <- err
		}()
		time.Sleep(5 * time.Millisecond)
		cancelWaiter()

		if err := <-waiterDone; !errors.Is(err, context.Canceled) {
			t.Fatalf("waiter err = %v, want context.Canceled", err)
		}
		close(release)
		got := <-leaderDone
		if got.err != nil || len(got.all) != 1 || got.all[0].SessionID != "leader-ok" {
			t.Fatalf("leader got (%+v, %v), want leader-ok", got.all, got.err)
		}
	})
}

type codedWakeErr struct {
	code string
	msg  string
}

func (e codedWakeErr) Error() string      { return e.msg }
func (e codedWakeErr) WakeReason() string { return e.code }

func TestLocalWakeOutcomeExposedInInbox(t *testing.T) {
	lb := newLocalBus(t)
	failNext := true
	lb.SetWaker(func(s Session) bool { return s.Agent == "claude" }, func(context.Context, Session, string) error {
		if failNext {
			return codedWakeErr{code: busproto.WakeReasonComposerNotReady, msg: "composer mismatch"}
		}
		return nil
	})
	lb.advance(time.Second)
	failed, err := lb.send(t, "aaaa1111", "bbbb", "first", func(r *busproto.SendRequest) { r.Wake = true })
	if err != nil {
		t.Fatal(err)
	}
	if err := lb.wakePending(ctx); err != nil {
		t.Fatal(err)
	}
	if messages, _ := deliver(lb.Bus, "bbbb3333", "", Limit{}); len(messages) != 1 {
		t.Fatalf("expected 1 message delivered: %+v", messages)
	}

	failNext = false
	lb.advance(time.Second)
	okMsg, err := lb.send(t, "aaaa1111", "bbbb", "second", func(r *busproto.SendRequest) { r.Wake = true })
	if err != nil {
		t.Fatal(err)
	}
	if err := lb.wakePending(ctx); err != nil {
		t.Fatal(err)
	}

	inbox, err := lb.inboxLocal(ctx, busproto.InboxQuery{Session: "aaaa1111", Agent: "claude", SentOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]busproto.InboxItem{}
	for _, m := range inbox.Messages {
		byID[m.ID] = m
	}
	if fm := byID[failed.ID]; fm.WakeOutcome != busproto.WakeOutcomeFailed || fm.WakeReason != busproto.WakeReasonComposerNotReady || fm.WakeAt == nil {
		t.Fatalf("failed local inbox item: %+v", fm)
	}
	if om := byID[okMsg.ID]; om.WakeOutcome != busproto.WakeOutcomeSubmitted || om.WakeReason != "" || om.WakeAt == nil {
		t.Fatalf("submitted local inbox item: %+v", om)
	}
}

type wakeReportServer struct {
	*fakeServer
	ackFn func(busproto.AckRequest) (busproto.AckResponse, error)
}

func (s *wakeReportServer) Ack(_ context.Context, req busproto.AckRequest) (busproto.AckResponse, error) {
	s.mu.Lock()
	s.ackReqs = append(s.ackReqs, req)
	s.mu.Unlock()
	return s.ackFn(req)
}

func TestWakeOutcomeSyncsAndDowngradesGracefully(t *testing.T) {
	t.Run("syncs_wakes_and_marks_done_or_rejected", func(t *testing.T) {
		srv := &wakeReportServer{
			fakeServer: newFakeServer(),
			ackFn: func(req busproto.AckRequest) (busproto.AckResponse, error) {
				var taken, rej []string
				for _, w := range req.Wakes {
					if w.ID == "m-ok" {
						taken = append(taken, w.ID)
					} else {
						rej = append(rej, w.ID)
					}
				}
				return busproto.AckResponse{Acked: []string{}, Rejected: []string{}, Read: []string{}, ReadRejected: []string{}, Wakes: taken, WakeRejected: rej}, nil
			},
		}
		p := &presenceSrc{}
		b := openBus(t, filepath.Join(t.TempDir(), "bus.db"), testConfig(srv, nil), p)
		p.set(sess("target-1", "antigravity", "/src/api", false))
		b.SetWaker(func(Session) bool { return true }, func(context.Context, Session, string) error {
			return codedWakeErr{code: busproto.WakeReasonPaneChanged, msg: "changed"}
		})
		now := b.cfg.Now()
		for _, id := range []string{"m-ok", "m-rej"} {
			env := busproto.Envelope{
				ID: id, ThreadID: id, From: "sender-1", FromAgent: "claude",
				ToSession: "target-1", ToAgent: "antigravity", Addressed: "session",
				Sender: busproto.SenderOwn, Intent: busproto.IntentInform,
				Body: "hi", Sent: now, ExpiresAt: now.Add(time.Hour), WakeRequested: true,
			}
			if err := b.st.upsertServer(ctx, b.st.db, env); err != nil {
				t.Fatal(err)
			}
		}
		if err := b.wakePending(ctx); err != nil {
			t.Fatal(err)
		}
		n, _, err := b.sendAcks(ctx)
		if err != nil || n != 2 {
			t.Fatalf("sendAcks = (%d, %v), want (2, nil)", n, err)
		}
		var ackOK, ackRej string
		if err := b.st.db.QueryRow(`SELECT ack FROM devbus_wakes WHERE message_id='m-ok'`).Scan(&ackOK); err != nil || ackOK != "done" {
			t.Fatalf("m-ok ack=%q err=%v", ackOK, err)
		}
		if err := b.st.db.QueryRow(`SELECT ack FROM devbus_wakes WHERE message_id='m-rej'`).Scan(&ackRej); err != nil || ackRej != "rejected" {
			t.Fatalf("m-rej ack=%q err=%v", ackRej, err)
		}
		if n, _, err := b.sendAcks(ctx); err != nil || n != 0 {
			t.Fatalf("expected no remaining owed acks, got (%d, %v)", n, err)
		}
	})

	t.Run("old_server_ignoring_wakes_does_not_spin_or_block_acks", func(t *testing.T) {
		srv := &wakeReportServer{
			fakeServer: newFakeServer(),
			ackFn: func(req busproto.AckRequest) (busproto.AckResponse, error) {
				// Older server ignores Wakes and only acks IDs.
				return busproto.AckResponse{Acked: req.IDs, Rejected: []string{}, Read: []string{}, ReadRejected: []string{}}, nil
			},
		}
		b := openBus(t, filepath.Join(t.TempDir(), "bus.db"), testConfig(srv, nil), nil)
		now := b.cfg.Now()
		if _, err := b.st.db.Exec(`INSERT INTO devbus_wakes(message_id,attempted_at,outcome,reason,ack) VALUES('m-wake',?,'failed','pane_not_found','owed')`, ms(now)); err != nil {
			t.Fatal(err)
		}
		env := busproto.Envelope{
			ID: "m-deliv", ThreadID: "m-deliv", From: "sender-1", FromAgent: "claude",
			ToSession: "target-1", ToAgent: "antigravity", Addressed: "session",
			Sender: busproto.SenderOwn, Intent: busproto.IntentInform,
			Body: "hi", Sent: now, ExpiresAt: now.Add(time.Hour),
		}
		if err := b.st.upsertServer(ctx, b.st.db, env); err != nil {
			t.Fatal(err)
		}
		if _, err := b.st.db.Exec(`UPDATE devbus_messages SET state='delivered', ack='owed' WHERE id='m-deliv'`); err != nil {
			t.Fatal(err)
		}
		n, _, err := b.sendAcks(ctx)
		if err != nil || n != 1 || len(srv.ackReqs[0].Wakes) != 0 {
			t.Fatalf("sendAcks = (%d, %v) with %+v, want the receipt alone", n, err, srv.ackReqs[0])
		}
		// The wake report goes alone; the server ignores it.
		n, _, err = b.sendAcks(ctx)
		if err != nil || n != 0 || len(srv.ackReqs) != 2 || len(srv.ackReqs[1].Wakes) != 1 {
			t.Fatalf("second sendAcks = (%d, %v), requests %+v", n, err, srv.ackReqs)
		}
		// Later rounds skip wakes for this server so runAcks does not spin.
		n, _, err = b.sendAcks(ctx)
		if err != nil || n != 0 || len(srv.ackReqs) != 2 {
			t.Fatalf("third sendAcks = (%d, %v), %d requests, want none sent", n, err, len(srv.ackReqs))
		}
	})

	// A server from before wake reports decodes strictly: it refuses any
	// request with the unknown field, with a problem document that has no
	// bus code. Receipts owed with a wake report must still reach it.
	t.Run("old_server_refusing_wakes_field_still_takes_receipts", func(t *testing.T) {
		srv := &wakeReportServer{
			fakeServer: newFakeServer(),
			ackFn: func(req busproto.AckRequest) (busproto.AckResponse, error) {
				if req.Wakes != nil {
					return busproto.AckResponse{}, &client.APIError{StatusCode: 400}
				}
				read := []string{}
				for _, r := range req.Read {
					read = append(read, r.ID)
				}
				return busproto.AckResponse{Acked: req.IDs, Rejected: []string{}, Read: read, ReadRejected: []string{}}, nil
			},
		}
		b := openBus(t, filepath.Join(t.TempDir(), "bus.db"), testConfig(srv, nil), nil)
		now := b.cfg.Now()
		if _, err := b.st.db.Exec(`INSERT INTO devbus_wakes(message_id,attempted_at,outcome,reason,ack) VALUES('m-deliv',?,'failed','pane_not_found','owed')`, ms(now)); err != nil {
			t.Fatal(err)
		}
		env := busproto.Envelope{
			ID: "m-deliv", ThreadID: "m-deliv", From: "sender-1", FromAgent: "claude",
			ToSession: "target-1", ToAgent: "antigravity", Addressed: "session",
			Sender: busproto.SenderOwn, Intent: busproto.IntentInform,
			Body: "hi", Sent: now, ExpiresAt: now.Add(time.Hour), WakeRequested: true,
		}
		if err := b.st.upsertServer(ctx, b.st.db, env); err != nil {
			t.Fatal(err)
		}
		if _, err := b.st.db.Exec(`UPDATE devbus_messages SET state='delivered', ack='owed' WHERE id='m-deliv'`); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 5; i++ {
			n, _, err := b.sendAcks(ctx)
			if err != nil {
				t.Fatalf("sendAcks round %d: %v", i, err)
			}
			if n == 0 {
				break
			}
		}
		var ack string
		if err := b.st.db.QueryRow(`SELECT ack FROM devbus_messages WHERE id='m-deliv'`).Scan(&ack); err != nil || ack == "owed" {
			t.Fatalf("delivery receipt still owed: ack=%q err=%v", ack, err)
		}
		if err := b.st.db.QueryRow(`SELECT ack FROM devbus_wakes WHERE message_id='m-deliv'`).Scan(&ack); err != nil || ack != "owed" {
			t.Fatalf("wake report ack=%q err=%v, want it kept owed for an upgraded server", ack, err)
		}
		sent := len(srv.ackReqs)
		if n, _, err := b.sendAcks(ctx); err != nil || n != 0 || len(srv.ackReqs) != sent {
			t.Fatalf("after the refusal sendAcks = (%d, %v), %d requests, want none more than %d", n, err, len(srv.ackReqs), sent)
		}
		// The server is upgraded: it reports another version, and the wake
		// report goes again.
		b.mu.Lock()
		b.wakesUnsupported.version = "older"
		b.mu.Unlock()
		srv.ackFn = func(req busproto.AckRequest) (busproto.AckResponse, error) {
			return busproto.AckResponse{Acked: []string{}, Rejected: []string{}, Read: []string{}, ReadRejected: []string{}, Wakes: []string{"m-deliv"}}, nil
		}
		if n, _, err := b.sendAcks(ctx); err != nil || n != 1 {
			t.Fatalf("after the upgrade sendAcks = (%d, %v), want (1, nil)", n, err)
		}
		if err := b.st.db.QueryRow(`SELECT ack FROM devbus_wakes WHERE message_id='m-deliv'`).Scan(&ack); err != nil || ack != "done" {
			t.Fatalf("wake report ack=%q err=%v, want done", ack, err)
		}
	})

	t.Run("old_server_400_on_wakes_only_stops_retrying", func(t *testing.T) {
		srv := &wakeReportServer{
			fakeServer: newFakeServer(),
			ackFn: func(req busproto.AckRequest) (busproto.AckResponse, error) {
				return busproto.AckResponse{}, fail(400, busproto.CodeBadRequest, "ids required")
			},
		}
		b := openBus(t, filepath.Join(t.TempDir(), "bus.db"), testConfig(srv, nil), nil)
		now := b.cfg.Now()
		if _, err := b.st.db.Exec(`INSERT INTO devbus_wakes(message_id,attempted_at,outcome,reason,ack) VALUES('m-wake',?,'failed','pane_not_found','owed')`, ms(now)); err != nil {
			t.Fatal(err)
		}
		n, _, err := b.sendAcks(ctx)
		if err != nil || n != 0 {
			t.Fatalf("sendAcks = (%d, %v), want (0, nil)", n, err)
		}
		n, _, err = b.sendAcks(ctx)
		if err != nil || n != 0 || len(srv.ackReqs) != 1 {
			t.Fatalf("expected single attempt, got n=%d err=%v reqs=%d", n, err, len(srv.ackReqs))
		}
	})
}
