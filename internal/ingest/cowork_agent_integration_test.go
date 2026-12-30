package ingest_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flopwire/flopwire/internal/agent"
	"github.com/flopwire/flopwire/internal/api"
	"github.com/flopwire/flopwire/internal/auth"
	"github.com/flopwire/flopwire/internal/client"
	"github.com/flopwire/flopwire/internal/devicesync"
	"github.com/flopwire/flopwire/internal/ingest"
	"github.com/flopwire/flopwire/internal/localindex"
	"github.com/flopwire/flopwire/internal/pgtest"
	"github.com/flopwire/flopwire/internal/retrieval"
	"github.com/flopwire/flopwire/internal/retrieval/format"
	"github.com/flopwire/flopwire/internal/store"
	"github.com/flopwire/flopwire/internal/syncproto"
	"github.com/flopwire/flopwire/internal/transcript"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

const chainNativeID = "11111111-2222-4333-8444-555555555555"

// These fixtures bridge the real collector, local capture ledger, authenticated
// policy endpoint, and PostgreSQL/MinIO evidence. Expectations come from the
// literal synthetic inputs, never from a second invocation of the parser.
type chainDevice struct {
	home, selected, metadata, main, child, companion string
	mainBytes, childBytes, companionBytes            []byte
	index                                            *localindex.Store
	syncDB                                           *sql.DB
	syncStore                                        *devicesync.Store
	spool                                            *devicesync.Spool
	sy                                               *devicesync.Syncer
	scheduler                                        *devicesync.Scheduler
	collector                                        *agent.Agent
	config                                           agent.Config
	client                                           *syncproto.Client
	stop                                             context.CancelFunc
	done                                             chan error
}

func chainWrite(t *testing.T, path string, body []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
}

func chainNativeRecord(session, native, text string) []byte {
	return []byte(fmt.Sprintf(`{"parentUuid":null,"cwd":"/sessions/qualification-workspace","sessionId":%q,"type":"user","message":{"role":"user","content":%q},"uuid":%q,"timestamp":"2026-10-06T11:00:00.000Z"}`+"\n", session, text, native))
}

func (d *chainDevice) writeMapping(t *testing.T, folders []string) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"sessionId": "qualification-app", "cliSessionId": chainNativeID, "cwd": "/sessions/qualification-workspace", "userSelectedFolders": folders})
	if err != nil {
		t.Fatal(err)
	}
	chainWrite(t, d.metadata, body)
}

// A test-only capability override is used while production advertises zero.
// The real authenticated capability handler runs first. Qualification of an
// enablement candidate must instead pass override=false and use its actual route.
type chainCapabilityServer struct {
	server   *ingest.Server
	override bool
	trace    *chainTrace
}

type chainTrace struct {
	mu    sync.Mutex
	lines []string
	holds []syncproto.PolicyPlacementsResponse
}

func (s *chainTrace) note(v any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.lines) < 24 {
		b, _ := json.Marshal(v)
		s.lines = append(s.lines, string(b))
	}
}

func (s chainCapabilityServer) ServeSync(w http.ResponseWriter, r *http.Request, device string) {
	if r.URL.Path == syncproto.PathFlush {
		var consumed bytes.Buffer
		header, _, err := syncproto.DecodeFlush(io.TeeReader(r.Body, &consumed))
		if err == nil {
			s.trace.note(struct {
				Device string
				Source syncproto.Source
			}{device, header.Source})
		}
		r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(consumed.Bytes()), r.Body))
	} else if r.URL.Path == syncproto.PathPolicyPlacements {
		var consumed bytes.Buffer
		var request syncproto.PolicyPlacementsRequest
		if json.NewDecoder(io.TeeReader(r.Body, &consumed)).Decode(&request) == nil {
			s.trace.note(struct {
				Device  string
				Request syncproto.PolicyPlacementsRequest
			}{device, request})
		}
		r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(consumed.Bytes()), r.Body))
		if request.ScopeStatus == syncproto.ScopeLimitHeld {
			recorded := httptest.NewRecorder()
			s.server.ServeSync(recorded, r, device)
			var ack syncproto.PolicyPlacementsResponse
			if recorded.Code == http.StatusOK && json.Unmarshal(recorded.Body.Bytes(), &ack) == nil {
				s.trace.mu.Lock()
				s.trace.holds = append(s.trace.holds, ack)
				s.trace.mu.Unlock()
			}
			for name, values := range recorded.Header() {
				w.Header()[name] = values
			}
			w.WriteHeader(recorded.Code)
			_, _ = w.Write(recorded.Body.Bytes())
			return
		}
	}
	if !s.override || r.URL.Path != syncproto.PathCapabilities {
		s.server.ServeSync(w, r, device)
		return
	}
	recorded := httptest.NewRecorder()
	s.server.ServeSync(recorded, r, device)
	if recorded.Code != http.StatusOK {
		for name, values := range recorded.Header() {
			w.Header()[name] = values
		}
		w.WriteHeader(recorded.Code)
		_, _ = w.Write(recorded.Body.Bytes())
		return
	}
	var capability syncproto.CapabilitiesResponse
	if err := json.Unmarshal(recorded.Body.Bytes(), &capability); err != nil {
		http.Error(w, "invalid real capability response", http.StatusInternalServerError)
		return
	}
	capability.PolicyPlacementsVersion = 1
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(capability)
}

type chainEnv struct {
	pool    *pgxpool.Pool
	queue   *ingest.Queue
	objects ingest.MinIO
	store   *store.Postgres
	userID  string
	trace   *chainTrace
}

func newChainEnv(t *testing.T) *chainEnv {
	t.Helper()
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, pgtest.NewDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := store.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	mc, bucket := pgtest.NewBucket(t)
	objects := ingest.MinIO{Client: mc, Bucket: bucket}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	e := &chainEnv{pool: pool, objects: objects, store: store.NewPostgres(pool, mc, bucket), userID: uuid.NewString()}
	e.queue = &ingest.Queue{Pool: pool, Objects: objects, Log: log}
	if _, err := pool.Exec(ctx, `INSERT INTO users(id,email,name,role,identity_type,created_at) VALUES($1,$2,'Qualification','member','human',now())`, e.userID, e.userID+"@example.test"); err != nil {
		t.Fatal(err)
	}
	return e
}

// Only credential identities are seeded. Conversation, source, generation,
// manifest, and recovered-provenance rows must come from actual uploaded bytes.
func (e *chainEnv) credential(t *testing.T, name string) (string, string) {
	t.Helper()
	id := uuid.NewString()
	token, hash, err := auth.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(context.Background(), `INSERT INTO devices(id,user_id,name,platform,created_at) VALUES($1,$2,$3,'darwin',now())`, id, e.userID, name); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(context.Background(), `INSERT INTO credentials(id,user_id,device_id,kind,token_hash,created_at) VALUES($1,$2,$3,'device',$4,now())`, uuid.NewString(), e.userID, id, hash); err != nil {
		t.Fatal(err)
	}
	return id, token
}

func newChainAPI(t *testing.T, e *chainEnv, override bool) *httptest.Server {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	server := &ingest.Server{Pool: e.pool, Objects: e.objects, Log: log, Queue: e.queue}
	r := &retrieval.Store{Pool: e.pool, Objects: e.objects, RefreshSession: func(ctx context.Context, id string) { e.queue.RefreshSession(ctx, id) }}
	trace := &chainTrace{}
	e.trace = trace
	t.Cleanup(func() {
		if t.Failed() {
			trace.mu.Lock()
			defer trace.mu.Unlock()
			for _, line := range trace.lines {
				t.Log("synthetic wire " + line)
			}
			rows, err := e.pool.Query(context.Background(), `SELECT device_id::text,path,file_id,owner_agent,owner_session_id FROM source_policy_identity ORDER BY path`)
			if err != nil {
				t.Log(err)
				return
			}
			defer rows.Close()
			for rows.Next() {
				var d, p, f, a, s string
				if err := rows.Scan(&d, &p, &f, &a, &s); err != nil {
					t.Log(err)
					return
				}
				t.Logf("synthetic owner device=%s path=%s file=%s agent=%s session=%s", d, p, f, a, s)
			}
			rows.Close()
			rows, err = e.pool.Query(context.Background(), `SELECT s.device_id::text,s.path,s.file_id,s.agent,COALESCE(s.session_key,''),s.storage_kind,COALESCE(s.parser,''),COALESCE(s.parent_path,p.path,''),COALESCE(s.parent_file_id,p.file_id,''),(SELECT count(*) FROM generations g WHERE g.source_id=s.id) FROM sources s LEFT JOIN sources p ON p.id=s.parent_source_id ORDER BY s.path`)
			if err != nil {
				t.Log(err)
				return
			}
			defer rows.Close()
			for rows.Next() {
				var d, p, f, a, s, k, v, parent, parentFile string
				var gens int
				if err := rows.Scan(&d, &p, &f, &a, &s, &k, &v, &parent, &parentFile, &gens); err != nil {
					t.Log(err)
					return
				}
				t.Logf("synthetic source device=%s path=%s file=%s agent=%s session=%s storage=%s parser=%s parent=%s/%s generations=%d", d, p, f, a, s, k, v, parent, parentFile, gens)
			}
		}
	})
	h := httptest.NewServer(api.New(e.store, api.Config{Logger: log, Sync: chainCapabilityServer{server: server, override: override, trace: trace}, Parse: e.queue, Retrieval: r}).Handler(nil))
	t.Cleanup(h.Close)
	return h
}

func newChainDevice(t *testing.T, deviceID, token string, h *httptest.Server) *chainDevice {
	t.Helper()
	home := t.TempDir()
	index, err := localindex.Open(filepath.Join(home, "index.db"), localindex.Options{DeviceID: deviceID, DeferCommit: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = index.Close() })
	if err := index.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	syncDB, err := sql.Open("sqlite", "file:"+index.Path()+"?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	syncDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = syncDB.Close() })
	syncStore, err := devicesync.NewStore(syncDB)
	if err != nil {
		t.Fatal(err)
	}
	spool, err := devicesync.OpenSpool(filepath.Join(home, "spool"), 4<<20)
	if err != nil {
		t.Fatal(err)
	}
	client := &syncproto.Client{Server: h.URL, Token: token, HTTP: h.Client()}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	sy, err := devicesync.NewSyncer(devicesync.Config{Logger: log, SealAfter: -1, Chunk: devicesync.ChunkParams{Min: 1024, Avg: 4096, Max: 16384}}, syncStore, spool, client)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sy.Close)
	d := &chainDevice{home: home, selected: filepath.Join(home, "selected"), index: index, syncDB: syncDB, syncStore: syncStore, spool: spool, sy: sy, client: client}
	d.scheduler = devicesync.NewScheduler(sy, devicesync.SchedulerConfig{Append: devicesync.Cadence{Debounce: time.Millisecond, MaxWait: time.Millisecond}, Document: devicesync.Cadence{Debounce: time.Millisecond, MaxWait: time.Millisecond}})
	d.config = agent.Config{Home: home, CoworkRoot: filepath.Join(home, "cowork"), DesktopCodeRoot: "-", ClaudeProjects: filepath.Join(home, "cli-projects"), CodexHome: filepath.Join(home, "codex"), DevinDB: "-", OpencodeDB: "-", OpencodeRegistry: "-", Workers: 2, Sync: d.scheduler, Logger: log, CoworkPolicy: &devicesync.PolicyClient{Server: h.URL, Token: token, HTTP: h.Client()}}
	d.metadata = filepath.Join(d.config.CoworkRoot, "account", "workspace", "qualification-app.json")
	project := filepath.Join(d.config.CoworkRoot, "account", "workspace", "qualification-app", ".claude", "projects", "-sessions-qualification-workspace")
	d.main = filepath.Join(project, chainNativeID+".jsonl")
	d.child = filepath.Join(project, chainNativeID, "subagents", "agent-cafe.jsonl")
	d.companion = filepath.Join(project, chainNativeID, "tool-results", "qualification.txt")
	d.mainBytes = chainNativeRecord(chainNativeID, "qualification-main", "full chain mapped parent evidence")
	d.mainBytes = append(d.mainBytes, []byte(fmt.Sprintf(`{"parentUuid":"qualification-main","cwd":"/sessions/qualification-workspace","sessionId":%q,"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"full chain mapped assistant evidence"}]},"uuid":"qualification-answer","timestamp":"2026-10-06T11:00:01.000Z"}`+"\n", chainNativeID))...)
	d.childBytes = chainNativeRecord("agent-cafe", "qualification-child", "full chain mapped child evidence")
	d.companionBytes = []byte("full chain mapped companion evidence\n")
	if err := os.MkdirAll(d.selected, 0700); err != nil {
		t.Fatal(err)
	}
	d.writeMapping(t, []string{d.selected})
	chainWrite(t, d.main, d.mainBytes)
	chainWrite(t, d.child, d.childBytes)
	chainWrite(t, d.companion, d.companionBytes)
	return d
}

func (d *chainDevice) start(t *testing.T) {
	t.Helper()
	d.collector = agent.New(d.index, d.config)
	ctx, cancel := context.WithCancel(context.Background())
	d.stop, d.done = cancel, make(chan error, 1)
	go func() { d.done <- d.scheduler.Run(ctx) }()
	t.Cleanup(func() { d.halt(t) })
}

func (d *chainDevice) halt(t *testing.T) {
	t.Helper()
	if d.stop == nil {
		return
	}
	d.stop()
	select {
	case <-d.done:
	case <-time.After(10 * time.Second):
		t.Fatal("qualification scheduler did not stop")
	}
	d.stop = nil
}

func (d *chainDevice) once(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := d.collector.Once(ctx); err != nil {
		t.Fatal(err)
	}
}

func chainEventually(t *testing.T, note string, fn func() error) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	var last error
	for time.Now().Before(deadline) {
		if last = fn(); last == nil {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("%s: %v", note, last)
}

func (e *chainEnv) source(d *chainDevice, deviceID, path string) (string, int64, int64, error) {
	var source string
	var generation, size int64
	err := e.pool.QueryRow(context.Background(), `SELECT s.id::text,g.generation,g.size FROM sources s JOIN generations g ON g.source_id=s.id WHERE s.device_id=$1 AND s.path=$2 ORDER BY g.generation DESC LIMIT 1`, deviceID, path).Scan(&source, &generation, &size)
	return source, generation, size, err
}

func (e *chainEnv) familyRaw(t *testing.T, d *chainDevice, deviceID string) {
	t.Helper()
	c := client.HTTP{Server: d.client.Server, Token: d.client.Token, Client: d.client.HTTP}
	for _, fixture := range []struct {
		path string
		body []byte
	}{{d.main, d.mainBytes}, {d.child, d.childBytes}, {d.companion, d.companionBytes}} {
		chainEventually(t, "literal archived bytes "+filepath.Base(fixture.path), func() error {
			if err := e.queue.Drain(context.Background()); err != nil {
				return err
			}
			source, generation, size, err := e.source(d, deviceID, fixture.path)
			if err != nil {
				return fmt.Errorf("%w; scheduler status=%+v", err, d.scheduler.Status())
			}
			if size != int64(len(fixture.body)) {
				return fmt.Errorf("archived size %d, want %d", size, len(fixture.body))
			}
			got, err := c.Raw(context.Background(), source, generation, 0, size)
			if err != nil {
				return err
			}
			if !bytes.Equal(got, fixture.body) {
				return fmt.Errorf("raw differs from literal fixture")
			}
			return nil
		})
	}
}

func chainHits(d *chainDevice, text string) (*format.Page, error) {
	c := client.HTTP{Server: d.client.Server, Token: d.client.Token, Client: d.client.HTTP}
	return c.Grep(context.Background(), format.GrepQuery{Pattern: text, Fixed: true}, format.Filters{Since: format.AllHistory})
}

func chainRequireRawHeld(t *testing.T, c client.HTTP, source string, gen, size int64) {
	t.Helper()
	_, err := c.Raw(context.Background(), source, gen, 0, size)
	var apiErr *client.APIError
	if !errors.As(err, &apiErr) || (apiErr.StatusCode != http.StatusForbidden && apiErr.StatusCode != http.StatusNotFound) {
		t.Fatalf("held raw response %v, want authenticated403/404", err)
	}
}

func (e *chainEnv) familyRows(t *testing.T, d *chainDevice, deviceID string) {
	t.Helper()
	firstLen := int64(len(chainNativeRecord(chainNativeID, "qualification-main", "full chain mapped parent evidence")))
	for _, want := range []struct {
		path, session, native, parent, role, text string
		line, offset, length                      int64
	}{
		{d.main, chainNativeID, "qualification-main#0", "", "user", "full chain mapped parent evidence", 1, 0, firstLen},
		{d.main, chainNativeID, "qualification-answer#0", "qualification-main", "assistant", "full chain mapped assistant evidence", 2, firstLen, int64(len(d.mainBytes)) - firstLen},
		{d.child, "agent-cafe", "qualification-child#0", "", "user", "full chain mapped child evidence", 1, 0, int64(len(d.childBytes))},
	} {
		var native, parent, kind, role, text, parser, path, file, sourceDevice, hash string
		var generation, line, offset, length, ordinal int64
		var part int
		var genExists bool
		err := e.pool.QueryRow(context.Background(), `SELECT m.native_id,COALESCE(m.parent_native_id,''),m.kind,COALESCE(m.role,''),m.text,m.parser,s.path,s.file_id,s.device_id::text,m.source_generation,m.line_no,m.byte_offset,m.byte_len,m.ordinal,m.part,encode(m.content_sha,'hex'),g.source_id IS NOT NULL FROM messages m JOIN conversations c ON c.id=m.conversation_id LEFT JOIN sources s ON s.id=m.source_id LEFT JOIN generations g ON g.source_id=m.source_id AND g.generation=m.source_generation WHERE c.device_id=$1 AND c.session_id=$2 AND m.native_id=$3 AND NOT m.superseded`, deviceID, want.session, want.native).Scan(&native, &parent, &kind, &role, &text, &parser, &path, &file, &sourceDevice, &generation, &line, &offset, &length, &ordinal, &part, &hash, &genExists)
		if err != nil {
			t.Fatal(err)
		}
		identity, err := transcript.StatIdentity(want.path)
		if err != nil {
			t.Fatal(err)
		}
		if native != want.native || parent != want.parent || kind != want.role || role != want.role || text != want.text || parser != "claude@4.1" || path != want.path || file != identity.ID.String() || sourceDevice != deviceID || generation != 0 || line != want.line || offset != want.offset || length != want.length || ordinal != want.offset*4096 || part != 0 || hash != fmt.Sprintf("%x", sha256.Sum256([]byte(want.text))) || !genExists {
			t.Fatalf("literal content/address/provenance differs for %s", want.native)
		}
	}
	var count int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM messages m JOIN conversations c ON c.id=m.conversation_id WHERE c.device_id=$1 AND NOT m.superseded`, deviceID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Fatalf("native semantic rows %d, want 3", count)
	}
	for _, path := range []string{d.main, d.child, d.companion} {
		chainEventually(t, "durable exact capture ACK "+path, func() error {
			var generation, size, entries, acked, tailSize int64
			var tailAcked, lost bool
			if err := d.syncDB.QueryRow(`SELECT g.generation,g.size,g.entries,g.acked,g.tail_size,g.tail_acked,g.lost FROM devsync_gens g JOIN devsync_sources s ON s.id=g.source_id WHERE s.path=?`, path).Scan(&generation, &size, &entries, &acked, &tailSize, &tailAcked, &lost); err != nil {
				return err
			}
			wantSize := len(d.mainBytes)
			if path == d.child {
				wantSize = len(d.childBytes)
			}
			if path == d.companion {
				wantSize = len(d.companionBytes)
			}
			// All three literal fixtures are shorter than the configured 1024-byte
			// minimum chunk, and automatic sealing is disabled.
			if generation != 0 || size != int64(wantSize) || entries != 0 || acked != 0 || tailSize != int64(wantSize) || !tailAcked || lost {
				return fmt.Errorf("native generation not exactly acknowledged: generation=%d size=%d entries=%d acked=%d tail=%d/%v lost=%v", generation, size, entries, acked, tailSize, tailAcked, lost)
			}
			return nil
		})
	}
}

// Production remains at capability zero during implementation qualification.
// A compiled capability-one candidate always uses its real capability response.
// FLOPWIRE_CHAIN_REAL_CAPABILITY=1 can also disable the development override.
func chainCapabilityOverride() bool {
	return syncproto.PolicyPlacementsVersion == 0 && os.Getenv("FLOPWIRE_CHAIN_REAL_CAPABILITY") != "1"
}

func TestCoworkAgentFullChainMappedFamily(t *testing.T) {
	e := newChainEnv(t)
	h := newChainAPI(t, e, chainCapabilityOverride())
	firstID, firstToken := e.credential(t, "chain-first")
	secondID, secondToken := e.credential(t, "chain-second")
	first := newChainDevice(t, firstID, firstToken, h)
	second := newChainDevice(t, secondID, secondToken, h)
	first.start(t)
	second.start(t)
	first.once(t)
	second.once(t)
	e.familyRaw(t, first, firstID)
	e.familyRaw(t, second, secondID)
	e.familyRows(t, first, firstID)
	e.familyRows(t, second, secondID)
	for _, d := range []*chainDevice{first, second} {
		var proofs int
		if err := d.syncDB.QueryRow(`SELECT count(*) FROM devsync_gens WHERE capture_proof IS NOT NULL`).Scan(&proofs); err != nil {
			t.Fatal(err)
		}
		if proofs != 3 {
			t.Fatalf("capture proofs %d, want 3 actual native files", proofs)
		}
	}
	page, err := chainHits(first, "full chain mapped parent evidence")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Hits) != 1 {
		t.Fatalf("folded identical text hits %d, want 1", len(page.Hits))
	}
	first.writeMapping(t, []string{})
	first.once(t)
	chainEventually(t, "device-scoped unknown mapping revocation", func() error {
		var hidden int
		if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM conversations WHERE device_id=$1 AND hidden_at IS NOT NULL AND session_id IN ($2,'agent-cafe')`, firstID, chainNativeID).Scan(&hidden); err != nil {
			return err
		}
		if hidden != 2 {
			return fmt.Errorf("hidden native family %d, want 2", hidden)
		}
		return nil
	})
	for _, path := range []string{first.main, first.child, first.companion} {
		source, gen, size, err := e.source(first, firstID, path)
		if err != nil {
			t.Fatal(err)
		}
		c := client.HTTP{Server: h.URL, Token: firstToken, Client: h.Client()}
		chainRequireRawHeld(t, c, source, gen, size)
	}
	e.familyRaw(t, second, secondID)
	first.writeMapping(t, []string{first.selected})
	first.once(t)
	e.familyRaw(t, first, firstID)
	first.config.UserRules = filepath.Join(first.home, "rules")
	chainWrite(t, first.config.UserRules, []byte("deny "+first.selected+"\n"))
	first.halt(t)
	first.sy.Close()
	var restartErr error
	first.sy, restartErr = devicesync.NewSyncer(devicesync.Config{Logger: first.config.Logger, SealAfter: -1}, first.syncStore, first.spool, first.client)
	if restartErr != nil {
		t.Fatal(restartErr)
	}
	t.Cleanup(first.sy.Close)
	first.scheduler = devicesync.NewScheduler(first.sy, devicesync.SchedulerConfig{})
	first.config.Sync = first.scheduler
	first.start(t)
	first.once(t)
	chainEventually(t, "restarted explicit folder denial", func() error {
		var visible int
		if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM conversations WHERE device_id=$1 AND hidden_at IS NULL`, firstID).Scan(&visible); err != nil {
			return err
		}
		if visible != 0 {
			return fmt.Errorf("visible denied conversations %d", visible)
		}
		return nil
	})
	e.familyRaw(t, second, secondID)
	// The agent must compact an over-limit scope through its real typed client.
	// Every folder here is a genuine synthetic host directory; none are VM paths.
	folders := []string{second.selected}
	for i := 0; i < 256; i++ {
		folder := filepath.Join(second.home, fmt.Sprintf("scope-%03d", i))
		if err := os.MkdirAll(folder, 0700); err != nil {
			t.Fatal(err)
		}
		folders = append(folders, folder)
	}
	second.writeMapping(t, folders)
	second.once(t)
	chainEventually(t, "compact scope overflow revokes actual native family", func() error {
		var hidden int
		if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM conversations WHERE device_id=$1 AND hidden_at IS NOT NULL AND session_id IN ($2,'agent-cafe')`, secondID, chainNativeID).Scan(&hidden); err != nil {
			return err
		}
		if hidden != 2 {
			return fmt.Errorf("overflow-hidden native family %d, want 2", hidden)
		}
		return nil
	})
	second.writeMapping(t, []string{second.selected})
	second.once(t)
	e.trace.mu.Lock()
	acks := append([]syncproto.PolicyPlacementsResponse(nil), e.trace.holds...)
	e.trace.mu.Unlock()
	if len(acks) == 0 {
		t.Fatal("agent overflow did not reach actual compact policy endpoint")
	}
	for _, ack := range acks {
		if ack.Allowed || ack.EvidenceScope != syncproto.EvidenceMapped || ack.Revision < 1 || len(ack.RequestDigest) != 64 {
			t.Fatalf("invalid actual compact hold ACK: %+v", ack)
		}
	}
	var scope string
	if err := e.pool.QueryRow(context.Background(), `SELECT scope_status FROM session_policy_placements WHERE device_id=$1 AND agent='claude' AND session_id=$2`, secondID, chainNativeID).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	if scope != syncproto.ScopeLimitHeld {
		t.Fatalf("durable compact scope %q, want limit-held", scope)
	}
	for _, path := range []string{second.main, second.child, second.companion} {
		source, gen, size, err := e.source(second, secondID, path)
		if err != nil {
			t.Fatal(err)
		}
		c := client.HTTP{Server: h.URL, Token: secondToken, Client: h.Client()}
		chainRequireRawHeld(t, c, source, gen, size)
	}
}

func TestCoworkAgentFullChainCapabilityZeroHolds(t *testing.T) {
	if syncproto.PolicyPlacementsVersion != 0 {
		t.Skip("capability-zero qualification applies to the disabled candidate")
	}
	e := newChainEnv(t)
	h := newChainAPI(t, e, false)
	id, token := e.credential(t, "capability-zero")
	d := newChainDevice(t, id, token, h)
	d.start(t)
	d.once(t)
	d.halt(t)
	var local, server, captured int
	if err := d.index.DB().QueryRow(`SELECT count(*) FROM messages WHERE NOT superseded`).Scan(&local); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM sources WHERE device_id=$1`, id).Scan(&server); err != nil {
		t.Fatal(err)
	}
	if err := d.syncDB.QueryRow(`SELECT count(*) FROM devsync_gens`).Scan(&captured); err != nil {
		t.Fatal(err)
	}
	if local != 3 || server != 0 || captured != 0 {
		t.Fatalf("capability-zero local=%d server=%d captured=%d, want 3/0/0", local, server, captured)
	}
}

type chainOutage struct {
	base  http.RoundTripper
	deny  atomic.Bool
	calls atomic.Int64
}

// Observe the real callbacks installed by Agent.New without replacing them.
type chainObservedScheduler struct {
	*devicesync.Scheduler
	filterDone     chan bool
	authorizeDone  chan error
	repairDone     chan error
	afterAuthorize func(*devicesync.CaptureAuthorization) error
}

func (s *chainObservedScheduler) SetFilter(fn func(devicesync.SourceSpec) bool) {
	s.Scheduler.SetFilter(func(sp devicesync.SourceSpec) bool {
		ok := fn(sp)
		select {
		case s.filterDone <- ok:
		default:
		}
		return ok
	})
}

func (s *chainObservedScheduler) SetAuthorize(fn func(context.Context, devicesync.SourceSpec) (*devicesync.CaptureAuthorization, error)) {
	s.Scheduler.SetAuthorize(func(ctx context.Context, sp devicesync.SourceSpec) (*devicesync.CaptureAuthorization, error) {
		a, err := fn(ctx, sp)
		if err == nil && a != nil && s.afterAuthorize != nil {
			if hookErr := s.afterAuthorize(a); hookErr != nil {
				if a.Release != nil {
					a.Release()
				}
				return nil, hookErr
			}
			original := a.OnError
			a.OnError = func(ctx context.Context, err error) {
				if original != nil {
					original(ctx, err)
				}
				select {
				case s.repairDone <- err:
				default:
				}
			}
		}
		select {
		case s.authorizeDone <- err:
		default:
		}
		return a, err
	})
}

func (o *chainOutage) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Path == syncproto.PathHas || r.URL.Path == syncproto.PathFlush {
		o.calls.Add(1)
		if o.deny.Load() {
			return nil, fmt.Errorf("synthetic evidence transport outage")
		}
	}
	return o.base.RoundTrip(r)
}

func TestCoworkAgentFullChainPendingRestartHolds(t *testing.T) {
	for _, mode := range []string{"rule change", "disabled root", "active authorized raw repair swap"} {
		t.Run(mode, func(t *testing.T) {
			e := newChainEnv(t)
			h := newChainAPI(t, e, chainCapabilityOverride())
			id, token := e.credential(t, "pending-restart")
			d := newChainDevice(t, id, token, h)
			// Keep this fixture to one real protected native file so each queued
			// byte is attributable to the exact root and rule change below.
			for _, path := range []string{d.child, d.companion} {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
			outage := &chainOutage{base: http.DefaultTransport}
			outage.deny.Store(true)
			d.client.HTTP = &http.Client{Transport: outage}
			d.start(t)
			d.once(t)
			chainEventually(t, "genuine protected pending native capture", func() error {
				var size int64
				var proof bool
				if err := d.syncDB.QueryRow(`SELECT size,capture_proof IS NOT NULL FROM devsync_gens WHERE acked<entries OR tail_acked=0`).Scan(&size, &proof); err != nil {
					return err
				}
				if !proof || size != int64(len(d.mainBytes)) || outage.calls.Load() == 0 {
					return fmt.Errorf("capture size=%d proof=%v calls=%d", size, proof, outage.calls.Load())
				}
				return nil
			})
			d.halt(t)
			d.sy.Close()
			if mode == "rule change" {
				d.config.UserRules = filepath.Join(d.home, "pending-rules")
				chainWrite(t, d.config.UserRules, []byte("deny "+d.selected+"\n"))
			} else if mode == "disabled root" {
				d.config.CoworkRoot = "-"
			} else {
				// A real missing spool forces any resume to need a fresh raw read.
				if err := os.RemoveAll(filepath.Join(d.home, "spool")); err != nil {
					t.Fatal(err)
				}
				var err error
				d.spool, err = devicesync.OpenSpool(filepath.Join(d.home, "spool"), 4<<20)
				if err != nil {
					t.Fatal(err)
				}
			}
			outage.deny.Store(false)
			before := outage.calls.Load()
			var err error
			d.sy, err = devicesync.NewSyncer(devicesync.Config{Logger: d.config.Logger, SealAfter: -1}, d.syncStore, d.spool, d.client)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(d.sy.Close)
			d.scheduler = devicesync.NewScheduler(d.sy, devicesync.SchedulerConfig{})
			observed := &chainObservedScheduler{Scheduler: d.scheduler, filterDone: make(chan bool, 8), authorizeDone: make(chan error, 8), repairDone: make(chan error, 8)}
			repairOpen := make(chan error, 1)
			if mode == "active authorized raw repair swap" {
				outside := filepath.Join(d.home, "outside-native.jsonl")
				chainWrite(t, outside, d.mainBytes)
				observed.afterAuthorize = func(a *devicesync.CaptureAuthorization) error {
					actualOpen := a.Open
					opens := 0
					a.Open = func(ctx context.Context, sp devicesync.SourceSpec) (*os.File, error) {
						opens++
						// The first actual contained open captures the unchanged file.
						// The second belongs to payload.readSource after its fresh Check,
						// because the genuinely pending tail is absent from the spool.
						if opens == 2 {
							if err := os.Remove(d.main); err != nil {
								return nil, err
							}
							if err := os.Symlink(outside, d.main); err != nil {
								return nil, err
							}
						}
						f, err := actualOpen(ctx, sp)
						if opens == 2 {
							repairOpen <- err
						}
						return f, err
					}
					return nil
				}
			}
			d.config.Sync = observed
			d.start(t)
			d.once(t)
			select {
			case <-observed.filterDone:
			case <-time.After(20 * time.Second):
				t.Fatal("persisted pending job never evaluated real agent filter")
			}
			if mode == "active authorized raw repair swap" {
				// Run can inspect persisted work before Once publishes its refreshed
				// scope. Initial held attempts are expected; require the actual ready
				// authorization that triggers the deterministic filesystem fault.
				chainEventually(t, "active repair receives refreshed actual authorization", func() error {
					select {
					case err := <-observed.authorizeDone:
						return err
					default:
						return fmt.Errorf("actual ready authorization not yet observed")
					}
				})
				select {
				case err := <-repairOpen:
					if err == nil || errors.Is(err, context.Canceled) {
						t.Fatalf("actual contained payload repair opener did not reject swap: %v", err)
					}
				case <-time.After(20 * time.Second):
					t.Fatal("actual second contained open in payload raw repair was never observed")
				}
				select {
				case err := <-observed.repairDone:
					if err == nil || errors.Is(err, context.Canceled) {
						t.Fatalf("raw repair was not actually rejected: %v", err)
					}
				case <-time.After(20 * time.Second):
					t.Fatal("actual authorized raw repair never completed rejection")
				}
			} else {
				chainEventually(t, "restarted pending capture authorization barrier", func() error {
					if queued := d.scheduler.Status().Queued; queued != 0 {
						return fmt.Errorf("%d queued/running capture jobs", queued)
					}
					return nil
				})
			}
			d.halt(t)
			var sources int
			if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM sources WHERE device_id=$1`, id).Scan(&sources); err != nil {
				t.Fatal(err)
			}
			if sources != 0 || outage.calls.Load() != before {
				t.Fatalf("held pending bytes reached transport/server: calls=%d->%d sources=%d", before, outage.calls.Load(), sources)
			}
		})
	}
}
