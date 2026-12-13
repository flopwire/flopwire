package devicebus

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flopwire/flopwire/internal/busproto"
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
