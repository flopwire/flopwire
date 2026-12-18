package agent

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flopwire/flopwire/internal/busproto"
	"github.com/flopwire/flopwire/internal/devicebus"
	"github.com/flopwire/flopwire/internal/localindex"
	"github.com/flopwire/flopwire/internal/transcript"
	"github.com/flopwire/flopwire/internal/transcript/antigravity"
)

const (
	agySession = "d18f778d-65eb-4daf-a402-244b505fae9a"
	agyInput   = `{"step_index":0,"type":"USER_INPUT","source":"USER_EXPLICIT","status":"DONE","content":"<USER_REQUEST>\nAntigravity canonical test prompt\n</USER_REQUEST>","created_at":"2026-11-24T12:04:06Z"}` + "\n"
)

func TestAntigravityDiscoveryAndCapture(t *testing.T) {
	f := newFixture(t, "-")
	f.cfg.AntigravityRoot = f.path("custom-brain")
	f.restart()
	writeAntigravityWorkspace(t, f.home, f.home)

	logs := filepath.Join(f.cfg.AntigravityRoot, agySession, ".system_generated", "logs")
	if err := os.MkdirAll(logs, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(logs, "transcript.jsonl")
	for _, p := range []string{path, filepath.Join(logs, "full_transcript.jsonl"), filepath.Join(logs, "other.jsonl")} {
		if err := os.WriteFile(p, []byte(agyInput), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(f.cfg.AntigravityRoot, agySession), filepath.Join(f.cfg.AntigravityRoot, "ec102b6f-5bea-419a-9dc4-555ef893421b")); err != nil {
		t.Fatal(err)
	}

	f.once()
	if count := f.count("SELECT count(*) FROM sources WHERE agent = 'antigravity'"); count != 1 {
		t.Fatalf("Antigravity sources = %d, want 1", count)
	}
	if got := f.find("Antigravity canonical test prompt", false); len(got) != 1 {
		t.Fatalf("Antigravity matches = %d, want 1", len(got))
	}
	spec, ok := f.rec.spec(path)
	if !ok || spec.Agent != transcript.AgentAntigravity || spec.Parser != antigravity.ParserName ||
		spec.SessionKey != agySession || spec.Root != f.cfg.AntigravityRoot || spec.StorageKind != transcript.StorageJSONLAppend {
		t.Fatalf("Antigravity sync spec = %+v, present = %v", spec, ok)
	}
}

func TestNewAntigravityConversationListedAfterWatch(t *testing.T) {
	f := newFixture(t, "-")
	f.cfg.AntigravityRoot = f.path("brain")
	if err := os.Mkdir(f.cfg.AntigravityRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	f.restart()
	f.once()

	w := newWatcher(f.cfg.Logger)
	defer w.close()
	f.a.rewatch(w)
	logs := filepath.Join(f.cfg.AntigravityRoot, agySession, ".system_generated", "logs")
	if err := os.MkdirAll(logs, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(logs, "transcript.jsonl")
	testHookAfterRootSweep = func() {
		if err := os.WriteFile(path, []byte(agyInput), 0o600); err != nil {
			t.Error(err)
		}
	}
	defer func() { testHookAfterRootSweep = nil }()
	f.a.scanDir(ctx, f.cfg.AntigravityRoot, w)
	f.a.mu.Lock()
	tracked := f.a.targets[path] != nil
	f.a.mu.Unlock()
	if !tracked {
		t.Fatal("Antigravity transcript created before its watch waits for the next sweep")
	}
}

func TestBusPlaceDiscoversAntigravitySession(t *testing.T) {
	f := newFixture(t, "-")
	f.cfg.AntigravityRoot = f.path("brain")
	f.restart()
	f.once()
	f.a.markDiscovered()

	path := antigravityPath(f.cfg.AntigravityRoot, agySession)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(agyInput), 0o600); err != nil {
		t.Fatal(err)
	}
	writeAntigravityWorkspace(t, f.home, f.home)

	var callers sync.WaitGroup
	for range 4 {
		callers.Go(func() {
			if err := f.a.BusPlace(ctx, agySession); err != nil {
				t.Error(err)
			}
		})
	}
	callers.Wait()

	if got := f.find("Antigravity canonical test prompt", false); len(got) != 1 {
		t.Fatalf("Antigravity matches = %d, want 1", len(got))
	}
	s := devicebus.Session{PresenceSession: busproto.PresenceSession{Agent: string(transcript.AgentAntigravity), SessionID: agySession}}
	if withheld, unplaced := f.a.busCheckPlacement(ctx, s); withheld || unplaced {
		t.Fatalf("newly placed session withheld = %v, unplaced = %v", withheld, unplaced)
	}
}

type antigravitySendRecorder struct {
	devicebus.Server
	requests []busproto.SendRequest
}

func (r *antigravitySendRecorder) Send(_ context.Context, req busproto.SendRequest) (busproto.SendResponse, error) {
	r.requests = append(r.requests, req)
	return busproto.SendResponse{}, nil
}

func TestSendRefreshesEstablishedAntigravitySession(t *testing.T) {
	f := newFixture(t, "-")
	f.cfg.AntigravityRoot = f.path("brain")
	srv := &antigravitySendRecorder{}
	b, err := devicebus.Open(f.path("bus.db"), devicebus.Config{
		Connect: func() (devicebus.Server, string) { return srv, "test" },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	f.cfg.Bus = b
	f.restart()

	path := antigravityPath(f.cfg.AntigravityRoot, agySession)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(agyInput), 0o600); err != nil {
		t.Fatal(err)
	}
	writeAntigravityWorkspace(t, f.home, f.home)
	f.once()
	f.a.markDiscovered()

	s := devicebus.Session{PresenceSession: busproto.PresenceSession{Agent: string(transcript.AgentAntigravity), SessionID: agySession}}
	if withheld, unplaced := f.a.busCheckPlacement(ctx, s); withheld || unplaced {
		t.Fatalf("original session withheld = %v, unplaced = %v", withheld, unplaced)
	}
	cachePath := f.path("cache/conversation_metadata.json")
	data, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	var cache struct {
		Conversations map[string]json.RawMessage `json:"conversations"`
	}
	if err := json.Unmarshal(data, &cache); err != nil {
		t.Fatal(err)
	}
	cache.Conversations["ec102b6f-5bea-419a-9dc4-555ef893421b"] = json.RawMessage(`{"is_internal":false,"summary":{"WorkspaceURIs":[]}}`)
	data, err = json.Marshal(cache)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cachePath, data, 0o600); err != nil {
		t.Fatal(err)
	}

	if withheld, unplaced := f.a.busCheckPlacement(ctx, s); !withheld || !unplaced {
		t.Fatalf("stale catalog withheld = %v, unplaced = %v", withheld, unplaced)
	}
	const later = `{"step_index":1,"type":"PLANNER_RESPONSE","source":"MODEL","status":"DONE","content":"Later unindexed response","created_at":"2026-11-24T12:04:07Z"}` + "\n"
	if err := os.WriteFile(path, []byte(agyInput+later), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Send(ctx, busproto.SendRequest{FromAgent: s.Agent, FromSession: agySession, To: "recipient", Body: "review requested"}); err != nil {
		t.Fatal(err)
	}
	if withheld, unplaced := f.a.busCheckPlacement(ctx, s); withheld || unplaced {
		t.Fatalf("unaffected session withheld = %v, unplaced = %v after refresh", withheld, unplaced)
	}
	if len(srv.requests) != 1 || srv.requests[0].FromSession != agySession {
		t.Fatalf("unexpected forwarded sends: %v", srv.requests)
	}
	if got := f.find("Later unindexed response", false); len(got) != 0 {
		t.Fatalf("catalog refresh also indexed %d new transcript messages", len(got))
	}
}

func TestAntigravityCatalogTightensUnchangedTranscript(t *testing.T) {
	f := newFixture(t, "-")
	f.cfg.AntigravityRoot = f.path("brain")
	blocked := f.path("private")
	f.cfg.UserRuleList = []string{"deny:" + blocked}
	var withheld atomic.Bool
	f.cfg.Withhold = func(_ context.Context, req localindex.Withhold) error {
		if req.Agent == transcript.AgentAntigravity && req.SessionID == agySession && req.Mode == "deny" {
			withheld.Store(true)
		}
		return nil
	}
	for _, dir := range []string{f.path("public"), blocked} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	f.restart()

	logs := filepath.Join(f.cfg.AntigravityRoot, agySession, ".system_generated", "logs")
	if err := os.MkdirAll(logs, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(logs, "transcript.jsonl")
	if err := os.WriteFile(path, []byte(agyInput), 0o600); err != nil {
		t.Fatal(err)
	}
	writeAntigravityWorkspace(t, f.home, f.path("public"))
	f.once()
	if got := f.find("Antigravity canonical test prompt", false); len(got) != 1 {
		t.Fatalf("initial Antigravity matches = %d, want 1", len(got))
	}
	spec, ok := f.rec.spec(path)
	if !ok || !f.a.allowUpload(spec) {
		t.Fatal("public Antigravity trajectory was withheld")
	}

	checkRef := func(want string) {
		t.Helper()
		for _, ref := range []string{agySession, agySession[:8], path + ":1"} {
			got, err := f.a.BusWithheld(ctx, ref)
			if err != nil || got != want {
				t.Fatalf("withheld ref %q = %q, %v, want %q", ref, got, err, want)
			}
		}
	}
	checkRef("")
	if blocked, err := f.a.BusRepoWithheld(ctx, "public"); err != nil || blocked {
		t.Fatalf("initial public repo withheld = %v, %v", blocked, err)
	}

	auth, err := f.a.authorizeCapture(ctx, spec)
	if err != nil || auth == nil {
		t.Fatalf("public Antigravity capture authorization = %v, %v", auth, err)
	}
	writeAntigravityWorkspace(t, f.home)
	err = auth.Check(ctx)
	auth.Release()
	if err == nil {
		t.Fatal("stale workspace catalog authorized capture")
	}
	for _, ref := range []string{agySession, agySession[:8], path + ":1"} {
		var pending *devicebus.PlacementPending
		if _, err := f.a.BusWithheld(ctx, ref); !errors.As(err, &pending) || pending.Session != agySession {
			t.Fatalf("stale ref %q: want pending placement, got %v", ref, err)
		}
	}
	if blocked, err := f.a.BusRepoWithheld(ctx, "public"); err != nil || !blocked {
		t.Fatalf("repo with stale placement withheld = %v, %v", blocked, err)
	}
	f.once()
	if f.a.allowUpload(spec) {
		t.Fatal("vacated workspace metadata retained the previous capture authorization")
	}

	s := devicebus.Session{PresenceSession: busproto.PresenceSession{Agent: string(transcript.AgentAntigravity), SessionID: agySession}}
	writeAntigravityWorkspace(t, f.home, f.path("public"), blocked)
	if withheld, unplaced := f.a.busCheckPlacement(ctx, s); !withheld || !unplaced {
		t.Fatalf("stale catalog withheld = %v, unplaced = %v", withheld, unplaced)
	}
	if err := f.a.admitUpload(ctx, spec); err != nil {
		t.Fatal(err)
	}
	if withheld, unplaced := f.a.busCheckPlacement(ctx, s); !withheld || unplaced {
		t.Fatalf("denied session withheld = %v, unplaced = %v", withheld, unplaced)
	}
	if got := f.find("Antigravity canonical test prompt", false); len(got) != 0 {
		t.Fatalf("Antigravity matches after deny = %d, want 0", len(got))
	}
	if f.a.allowUpload(spec) {
		t.Fatal("a denied secondary workspace failed to withhold the trajectory")
	}
	if !withheld.Load() {
		t.Fatal("catalog tightening did not request deletion of the previously eligible server copy")
	}
}

func writeAntigravityWorkspace(t *testing.T, home string, paths ...string) {
	t.Helper()
	uris := make([]string, 0, len(paths))
	for _, path := range paths {
		uris = append(uris, (&url.URL{Scheme: "file", Path: path}).String())
	}
	cache := map[string]any{"conversations": map[string]any{
		agySession: map[string]any{"is_internal": false, "summary": map[string]any{"WorkspaceURIs": uris}},
	}}
	data, err := json.Marshal(cache)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, "cache")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "conversation_metadata.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAntigravityInternalCacheCannotAuthorizeUnplaceableUpload(t *testing.T) {
	f := newFixture(t, "-")
	f.cfg.AntigravityRoot = f.path("brain")
	f.cfg.Unplaceable = "allow"
	f.restart()

	logs := filepath.Join(f.cfg.AntigravityRoot, agySession, ".system_generated", "logs")
	if err := os.MkdirAll(logs, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(logs, "transcript.jsonl")
	if err := os.WriteFile(path, []byte(agyInput), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := f.path("cache")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	cache := `{"conversations":{"` + agySession + `":{"is_internal":true,"summary":{"WorkspaceURIs":[]}}}}`
	if err := os.WriteFile(filepath.Join(dir, "conversation_metadata.json"), []byte(cache), 0o600); err != nil {
		t.Fatal(err)
	}

	f.once()
	if _, ok := f.rec.spec(path); ok {
		t.Fatal("cache-only internal conversation was handed to sync")
	}
	if got := f.find("Antigravity canonical test prompt", false); len(got) != 1 {
		t.Fatalf("locally searchable Antigravity matches = %d, want 1", len(got))
	}
}

func TestAntigravityQuietChildAnnouncesChangedLineage(t *testing.T) {
	f := newFixture(t, "-")
	f.cfg.AntigravityRoot = f.path("brain")
	f.restart()

	path := antigravityPath(f.cfg.AntigravityRoot, agySession)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(agyInput), 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", f.path("conversation_summaries.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`PRAGMA journal_mode=WAL; CREATE TABLE conversation_summaries (
		conversation_id TEXT PRIMARY KEY, workspace_uris TEXT, title TEXT, parent_conversation_id TEXT, nesting_depth INTEGER
	)`); err != nil {
		t.Fatal(err)
	}
	const before = "ec102b6f-5bea-419a-9dc4-555ef893421b"
	const after = "84ced349-89e3-4e73-9f15-dcbf5e0a958c"
	for _, parent := range []string{before, after} {
		parentPath := antigravityPath(f.cfg.AntigravityRoot, parent)
		if err := os.MkdirAll(filepath.Dir(parentPath), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(parentPath, []byte(agyInput), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	assertLineage := func(parent string, depth int) {
		t.Helper()
		var native, resolved string
		var gotDepth int
		if err := f.store.DB().QueryRow(`SELECT COALESCE(c.parent_session_id,''), COALESCE(p.session_id,''), c.depth
			FROM conversations c LEFT JOIN conversations p ON p.id=c.parent_conversation_id
			WHERE c.agent='antigravity' AND c.session_id=?`, agySession).Scan(&native, &resolved, &gotDepth); err != nil {
			t.Fatal(err)
		}
		if native != parent || resolved != parent || gotDepth != depth {
			t.Fatalf("local lineage = %q, %q, %d; want parent %q at depth %d", native, resolved, gotDepth, parent, depth)
		}
	}
	workspaces, err := json.Marshal([]string{(&url.URL{Scheme: "file", Path: f.home}).String()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO conversation_summaries VALUES
		(?, ?, '', '', 0), (?, ?, '', '', 0), (?, ?, '', ?, 1)`, before, workspaces, after, workspaces, agySession, workspaces, before); err != nil {
		t.Fatal(err)
	}
	f.once()
	assertLineage(before, 1)
	original, ok := f.rec.spec(path)
	if !ok || original.AntigravityLineage == nil ||
		original.AntigravityLineage.ParentSessionID != before || original.AntigravityLineage.Depth != 1 {
		t.Fatalf("initial child spec = %+v, found = %v", original, ok)
	}

	// Activity in another conversation changes the WAL even though this
	// queued child's placement and lineage are unchanged.
	if _, err := db.Exec(`UPDATE conversation_summaries SET title = 'renamed' WHERE conversation_id = ?`, after); err != nil {
		t.Fatal(err)
	}
	if err := f.a.admitUpload(ctx, original); err != nil {
		t.Fatalf("queued child after unrelated catalog write: %v", err)
	}
	if auth, err := f.a.authorizeCapture(ctx, original); err != nil {
		t.Fatalf("capture after unrelated catalog write: %v", err)
	} else {
		auth.Release()
	}

	if _, err := db.Exec(`UPDATE conversation_summaries SET parent_conversation_id = ? WHERE conversation_id = ?`, after, agySession); err != nil {
		t.Fatal(err)
	}
	if err := f.a.admitUpload(ctx, original); err != nil {
		t.Fatal(err)
	}
	if auth, err := f.a.authorizeCapture(ctx, original); err == nil {
		auth.Release()
		t.Fatal("stale child lineage authorized for upload")
	}
	f.once()
	assertLineage(after, 1)
	updated, ok := f.rec.spec(path)
	if !ok || updated.AntigravityLineage == nil ||
		updated.AntigravityLineage.ParentSessionID != after || updated.AntigravityLineage.Depth != 1 {
		t.Fatalf("quiet child spec = %+v, found = %v", updated, ok)
	}
	if auth, err := f.a.authorizeCapture(ctx, updated); err != nil {
		t.Fatalf("updated child lineage: %v", err)
	} else {
		auth.Release()
	}

	if _, err := db.Exec(`UPDATE conversation_summaries SET parent_conversation_id = '', nesting_depth = 0
		WHERE conversation_id = ?`, agySession); err != nil {
		t.Fatal(err)
	}
	f.once()
	assertLineage("", 0)
	root, ok := f.rec.spec(path)
	if !ok || root.AntigravityLineage == nil ||
		root.AntigravityLineage.ParentSessionID != "" || root.AntigravityLineage.Depth != 0 {
		t.Fatalf("explicit root spec = %+v, found = %v", root, ok)
	}
}

func TestReplyRefreshesAntigravityRecipientAndRefs(t *testing.T) {
	for _, target := range []string{"recipient", "address", "path", "vanished"} {
		t.Run(target, func(t *testing.T) {
			f := newFixture(t, "-")
			f.cfg.AntigravityRoot = f.path("brain")
			blocked := f.path("private")
			f.cfg.UserRuleList = []string{"deny:" + blocked}
			srv := &antigravitySendRecorder{}
			b, err := devicebus.Open(f.path("bus.db"), devicebus.Config{
				Connect: func() (devicebus.Server, string) { return srv, "test" },
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { b.Close() })
			f.cfg.Bus = b
			f.restart()
			path := antigravityPath(f.cfg.AntigravityRoot, agySession)
			for _, dir := range []string{filepath.Dir(path), blocked} {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(path, []byte(agyInput), 0600); err != nil {
				t.Fatal(err)
			}
			writeAntigravityWorkspace(t, f.home, f.home)
			f.once()
			f.a.markDiscovered()
			req := busproto.SendRequest{FromAgent: "claude", FromSession: alphaID, To: agySession, Body: "reviewed", ReplyTo: "m0000000000000001"}
			switch target {
			case "address":
				req.To, req.Refs = "remote-recipient", []string{agySession[:8] + "/1"}
			case "path":
				req.To, req.Refs = "remote-recipient", []string{path + ":1"}
			}
			writeAntigravityWorkspace(t, f.home, f.home, f.home)
			if target == "vanished" {
				b.SetPlace(func(ctx context.Context, _ string) error {
					if err := os.Remove(path); err != nil {
						return err
					}
					return f.a.Once(ctx)
				})
				_, err := b.Send(ctx, req)
				var refusal *busproto.Error
				if !errors.As(err, &refusal) || refusal.Code != busproto.CodePlacementPending || len(srv.requests) != 0 {
					t.Fatalf("vanished local recipient: err=%v, sends=%d", err, len(srv.requests))
				}
				return
			}
			before := len(srv.requests)
			if _, err := b.Send(ctx, req); err != nil {
				t.Fatal(err)
			}
			if len(srv.requests) != before+1 || srv.requests[before].ReplyTo != req.ReplyTo {
				t.Fatal("reply was not forwarded exactly once")
			}
			writeAntigravityWorkspace(t, f.home, blocked)
			_, err = b.Send(ctx, req)
			var refusal *busproto.Error
			if !errors.As(err, &refusal) || refusal.Code != busproto.CodeWithheldSession || len(srv.requests) != before+1 {
				t.Fatalf("denied reply: err=%v, sends=%d", err, len(srv.requests))
			}
		})
	}
}

func openTestAntigravityCatalogDB(t *testing.T, dbPath string, workspacesJSON string, sessions ...string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`PRAGMA journal_mode=WAL; CREATE TABLE conversation_summaries (
		conversation_id TEXT PRIMARY KEY, workspace_uris TEXT, title TEXT, parent_conversation_id TEXT, nesting_depth INTEGER
	)`); err != nil {
		t.Fatal(err)
	}
	for _, sid := range sessions {
		if _, err := db.Exec(`INSERT INTO conversation_summaries VALUES (?, ?, '', '', 0)`, sid, workspacesJSON); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func TestAntigravitySendNotBlockedByCaptureScopeLock(t *testing.T) {
	f := newFixture(t, "-")
	f.cfg.AntigravityRoot = f.path("brain")
	srv := &antigravitySendRecorder{}
	b, err := devicebus.Open(f.path("bus.db"), devicebus.Config{
		Connect: func() (devicebus.Server, string) { return srv, "test" },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	f.cfg.Bus = b
	f.restart()

	path := antigravityPath(f.cfg.AntigravityRoot, agySession)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(agyInput), 0o600); err != nil {
		t.Fatal(err)
	}
	writeAntigravityWorkspace(t, f.home, f.home)
	f.once()
	f.a.markDiscovered()

	// Invalidate the catalog so Send must refresh it.
	writeAntigravityWorkspace(t, f.home, f.home, f.home)

	// Hold captureScopeMu.RLock() and queue a Lock() writer until TryRLock fails.
	f.a.captureScopeMu.RLock()
	writerDone := make(chan struct{})
	go func() {
		f.a.captureScopeMu.Lock()
		f.a.captureScopeMu.Unlock()
		close(writerDone)
	}()
	deadline := time.Now().Add(2 * time.Second)
	for f.a.captureScopeMu.TryRLock() {
		f.a.captureScopeMu.RUnlock()
		if time.Now().After(deadline) {
			f.a.captureScopeMu.RUnlock()
			<-writerDone
			t.Fatal("writer did not queue on captureScopeMu")
		}
		time.Sleep(time.Millisecond)
	}

	sendCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, sendErr := b.Send(sendCtx, busproto.SendRequest{
		FromAgent:   "claude",
		FromSession: alphaID,
		To:          agySession,
		Body:        "not blocked by captureScopeMu",
	})
	f.a.captureScopeMu.RUnlock()
	<-writerDone

	if sendErr != nil {
		t.Fatalf("send failed under captureScopeMu contention: %v", sendErr)
	}
	if len(srv.requests) != 1 || srv.requests[0].To != agySession {
		t.Fatalf("unexpected forwarded sends: %+v", srv.requests)
	}
}

func TestAntigravityPresenceSurvivesUnrelatedCatalogWrite(t *testing.T) {
	f := newFixture(t, "-")
	f.cfg.AntigravityRoot = f.path("brain")
	f.restart()
	f.a.antigravityHolders = func(context.Context, string) (map[string]int, bool) {
		return map[string]int{agySession: 4242}, true
	}
	f.a.procName = func(int) string { return "agy" }
	f.a.procStart = func(int) (time.Time, bool) { return time.Unix(1700000000, 0), true }

	path := antigravityPath(f.cfg.AntigravityRoot, agySession)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(agyInput), 0o600); err != nil {
		t.Fatal(err)
	}
	const otherSession = "84ced349-89e3-4e73-9f15-dcbf5e0a958c"
	workspaces, err := json.Marshal([]string{(&url.URL{Scheme: "file", Path: f.home}).String()})
	if err != nil {
		t.Fatal(err)
	}
	db := openTestAntigravityCatalogDB(t, f.path("conversation_summaries.db"), string(workspaces), agySession, otherSession)
	f.once()
	f.a.markDiscovered()

	if _, err := db.Exec(`UPDATE conversation_summaries SET title = 'unrelated update' WHERE conversation_id = ?`, otherSession); err != nil {
		t.Fatal(err)
	}
	sessions, err := f.a.BusPresence(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range sessions {
		if s.Agent == string(transcript.AgentAntigravity) && s.SessionID == agySession {
			if s.Withheld || s.Unplaced {
				t.Fatalf("Antigravity session withheld=%v unplaced=%v after unrelated WAL write", s.Withheld, s.Unplaced)
			}
			return
		}
	}
	t.Fatalf("Antigravity session %s missing from BusPresence after unrelated WAL write", agySession)
}

func TestAntigravityCaptureCheckSurvivesUnrelatedWALWrite(t *testing.T) {
	f := newFixture(t, "-")
	f.cfg.AntigravityRoot = f.path("brain")
	blocked := f.path("private")
	if err := os.MkdirAll(blocked, 0o700); err != nil {
		t.Fatal(err)
	}
	f.cfg.UserRuleList = []string{"deny:" + blocked}
	f.restart()

	path := antigravityPath(f.cfg.AntigravityRoot, agySession)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(agyInput), 0o600); err != nil {
		t.Fatal(err)
	}
	const otherSession = "84ced349-89e3-4e73-9f15-dcbf5e0a958c"
	allowedWS, err := json.Marshal([]string{(&url.URL{Scheme: "file", Path: f.home}).String()})
	if err != nil {
		t.Fatal(err)
	}
	db := openTestAntigravityCatalogDB(t, f.path("conversation_summaries.db"), string(allowedWS), agySession, otherSession)
	f.once()

	spec, ok := f.rec.spec(path)
	if !ok {
		t.Fatal("Antigravity source was not offered to sync")
	}
	auth, err := f.a.authorizeCapture(ctx, spec)
	if err != nil {
		t.Fatalf("authorizeCapture: %v", err)
	}
	defer auth.Release()

	if _, err := db.Exec(`UPDATE conversation_summaries SET title = 'unrelated step' WHERE conversation_id = ?`, otherSession); err != nil {
		t.Fatal(err)
	}
	if err := auth.Check(ctx); err != nil {
		t.Fatalf("unrelated WAL write aborted capture check: %v", err)
	}

	deniedWS, err := json.Marshal([]string{
		(&url.URL{Scheme: "file", Path: f.home}).String(),
		(&url.URL{Scheme: "file", Path: blocked}).String(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE conversation_summaries SET workspace_uris = ? WHERE conversation_id = ?`, string(deniedWS), agySession); err != nil {
		t.Fatal(err)
	}
	if err := auth.Check(ctx); err == nil {
		t.Fatal("capture check authorized session after denied workspace was added")
	}
}

func TestAntigravitySendSurvivesConcurrentWALChurn(t *testing.T) {
	f := newFixture(t, "-")
	f.cfg.AntigravityRoot = f.path("brain")
	srv := &antigravitySendRecorder{}
	b, err := devicebus.Open(f.path("bus.db"), devicebus.Config{
		Connect: func() (devicebus.Server, string) { return srv, "test" },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	f.cfg.Bus = b
	f.restart()

	path := antigravityPath(f.cfg.AntigravityRoot, agySession)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(agyInput), 0o600); err != nil {
		t.Fatal(err)
	}
	const otherSession = "84ced349-89e3-4e73-9f15-dcbf5e0a958c"
	workspaces, err := json.Marshal([]string{(&url.URL{Scheme: "file", Path: f.home}).String()})
	if err != nil {
		t.Fatal(err)
	}
	db := openTestAntigravityCatalogDB(t, f.path("conversation_summaries.db"), string(workspaces), agySession, otherSession)
	f.once()
	f.a.markDiscovered()

	stop := make(chan struct{})
	churnDone := make(chan struct{})
	go func() {
		defer close(churnDone)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			_, _ = db.Exec(`UPDATE conversation_summaries SET title = ? WHERE conversation_id = ?`,
				"churn-"+string(rune('a'+i%26)), otherSession)
			time.Sleep(60 * time.Millisecond)
		}
	}()
	defer func() {
		close(stop)
		<-churnDone
	}()

	const sends = 10
	for i := range sends {
		if _, err := db.Exec(`UPDATE conversation_summaries SET title = ? WHERE conversation_id = ?`,
			"pre-send-"+string(rune('0'+i)), otherSession); err != nil {
			t.Fatal(err)
		}
		if _, err := b.Send(ctx, busproto.SendRequest{
			FromAgent:   "claude",
			FromSession: alphaID,
			To:          agySession,
			Body:        "message under WAL churn " + string(rune('0'+i)),
		}); err != nil {
			t.Fatalf("send %d failed under concurrent WAL churn: %v", i, err)
		}
	}
	if len(srv.requests) != sends {
		t.Fatalf("forwarded sends = %d, want %d", len(srv.requests), sends)
	}
}

func TestAntigravityConcurrentDenyDuringIndexPurgesLocalRows(t *testing.T) {
	f := newFixture(t, "-")
	f.cfg.AntigravityRoot = f.path("brain")
	blocked := f.path("private")
	if err := os.MkdirAll(blocked, 0o700); err != nil {
		t.Fatal(err)
	}
	f.cfg.UserRuleList = []string{"deny:" + blocked}
	f.restart()

	path := antigravityPath(f.cfg.AntigravityRoot, agySession)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(agyInput), 0o600); err != nil {
		t.Fatal(err)
	}
	allowedWS, err := json.Marshal([]string{(&url.URL{Scheme: "file", Path: f.home}).String()})
	if err != nil {
		t.Fatal(err)
	}
	deniedWS, err := json.Marshal([]string{
		(&url.URL{Scheme: "file", Path: f.home}).String(),
		(&url.URL{Scheme: "file", Path: blocked}).String(),
	})
	if err != nil {
		t.Fatal(err)
	}
	db := openTestAntigravityCatalogDB(t, f.path("conversation_summaries.db"), string(allowedWS), agySession)

	parser := f.a.antigravity.(*antigravity.Parser)
	origLookup := parser.LookupMetadata
	var triggered atomic.Bool
	parser.LookupMetadata = func(callCtx context.Context, id string) (antigravity.Metadata, error) {
		if id == agySession && triggered.CompareAndSwap(false, true) {
			if _, err := db.Exec(`UPDATE conversation_summaries SET workspace_uris = ? WHERE conversation_id = ?`,
				string(deniedWS), agySession); err != nil {
				return antigravity.Metadata{}, err
			}
			if err := f.a.ensureAntigravityCatalog(callCtx); err != nil {
				return antigravity.Metadata{}, err
			}
		}
		return origLookup(callCtx, id)
	}

	f.once()
	if !triggered.Load() {
		t.Fatal("LookupMetadata hook never triggered during Antigravity parse")
	}
	if hits := f.find("Antigravity canonical test prompt", true); len(hits) != 0 {
		t.Fatalf("denied session left %d indexed matches after concurrent refresh", len(hits))
	}
	if n := f.count(`SELECT count(*) FROM conversations WHERE agent = 'antigravity' AND session_id = ?`, agySession); n != 0 {
		t.Fatalf("denied session left %d conversation rows after concurrent refresh", n)
	}
}
