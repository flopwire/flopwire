package localindex

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/flopwire/flopwire/internal/transcript"
	"github.com/google/uuid"
)

// SourceState is a source row with its watermark.
type SourceState struct {
	ID          int64
	Source      transcript.Source
	Generation  int64                 // current generation; 0 before the first
	Watermark   *transcript.Watermark // nil until the first save
	CursorState []byte
	Extraction  *transcript.ExtractionCheckpoint
}

// EnsureSource returns the source row for (device, path, file id), creating
// it on first sight. A new file identity at the same path is a new source.
func (s *Store) EnsureSource(ctx context.Context, src transcript.Source) (SourceState, error) {
	var st SourceState
	err := s.send(ctx, s.ensureSourceRequest(ctx, src, &st))
	return st, err
}

// ensureSourceRequest shares the actual API policy and SQL callback with
// transaction-level qualification. Source metadata is not an extractor input.
func (s *Store) ensureSourceRequest(ctx context.Context, src transcript.Source, st *SourceState) writeReq {
	return writeReq{ctx: ctx, done: make(chan error, 1), projection: projectionPreserveSource, fn: func(w *writeTx) error {
		_, err := w.exec(`INSERT INTO sources (device_id, agent, path, file_id, session_key, storage_kind, parser, first_seen_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (device_id, path, file_id) DO UPDATE SET
			  session_key = coalesce(excluded.session_key, session_key), parser = excluded.parser`,
			s.opts.DeviceID, string(src.Agent), src.Path, src.FileID.String(), nullStr(src.SessionKey),
			string(src.StorageKind), src.Parser, time.Now().UnixMilli())
		if err != nil {
			return err
		}
		*st, err = loadSource(w.ctx, w.tx, `WHERE device_id = ? AND path = ? AND file_id = ?`, s.opts.DeviceID, src.Path, src.FileID.String())
		return err
	}}
}

// SourcesByPath returns every source row recorded at path (one per file
// identity seen there), newest first. Source reads run on the writer, so
// they see writes not yet committed (Options.DeferCommit); on a read-only
// store they use the read pool.
func (s *Store) SourcesByPath(ctx context.Context, path string) ([]SourceState, error) {
	var out []SourceState
	err := s.readSources(ctx, func(ctx context.Context, q dbtx) error {
		var err error
		out, err = sourcesWith(ctx, q, sourceCols, `WHERE device_id = ? AND path = ? ORDER BY id DESC`, s.opts.DeviceID, path)
		return err
	})
	return out, err
}

// HasSources reports whether the index holds any source: false until the
// agent has indexed a first transcript.
func (s *Store) HasSources(ctx context.Context) (bool, error) {
	var ok bool
	err := s.readSources(ctx, func(ctx context.Context, q dbtx) error {
		return q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sources)`).Scan(&ok)
	})
	return ok, err
}

// Source loads one source row by id.
func (s *Store) Source(ctx context.Context, id int64) (SourceState, error) {
	var st SourceState
	err := s.readSources(ctx, func(ctx context.Context, q dbtx) error {
		var err error
		st, err = loadSource(ctx, q, `WHERE id = ?`, id)
		return err
	})
	return st, err
}

// dbtx is a transaction or a pool.
type dbtx interface {
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
}

// readSources runs fn on the writer, or on the read pool of a read-only
// store. Callbacks and their callees must issue SELECTs only: this audited
// boundary preserves existing projection checkpoints, but cannot seed them.
func (s *Store) readSources(ctx context.Context, fn func(context.Context, dbtx) error) error {
	if s.readOnly {
		return fn(ctx, s.rdb)
	}
	return s.send(ctx, writeReq{ctx: ctx, done: make(chan error, 1), projection: projectionRead, fn: func(w *writeTx) error { return fn(w.ctx, w.tx) }})
}

func sourcesWith(ctx context.Context, q dbtx, cols, where string, args ...any) ([]SourceState, error) {
	rows, err := q.QueryContext(ctx, cols+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SourceState
	for rows.Next() {
		st, err := scanSource(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

const sourceCols = `SELECT id, agent, path, file_id, session_key, storage_kind, parser, generation,
	wm_dev, wm_ino, wm_size, wm_ctime, wm_sampled_at, wm_offset, wm_line_no,
	wm_head_len, wm_head_hash, wm_anchor_len, wm_anchor_hash, wm_content_hash, wm_hash_state, cursor_state, extraction_report FROM sources `

// sourceColsNoState is sourceCols without the cursor state, which can be
// large (Codex keeps its seen-message set there).
const sourceColsNoState = `SELECT id, agent, path, file_id, session_key, storage_kind, parser, generation,
	wm_dev, wm_ino, wm_size, wm_ctime, wm_sampled_at, wm_offset, wm_line_no,
	wm_head_len, wm_head_hash, wm_anchor_len, wm_anchor_hash, NULL, NULL, NULL, extraction_report FROM sources `

func loadSource(ctx context.Context, q dbtx, where string, args ...any) (SourceState, error) {
	return scanSource(q.QueryRowContext(ctx, sourceCols+where, args...))
}

func scanSource(sc interface{ Scan(...any) error }) (SourceState, error) {
	var (
		report                         sql.NullString
		st                             SourceState
		agent, fileID, kind            string
		sessionKey                     sql.NullString
		dev, ino, size, ctime, sampled sql.NullInt64
		off, line, headLen, anchorLen  sql.NullInt64
		headHash, anchorHash           []byte
		contentHash, hashState         []byte
	)
	err := sc.Scan(
		&st.ID, &agent, &st.Source.Path, &fileID, &sessionKey, &kind, &st.Source.Parser, &st.Generation,
		&dev, &ino, &size, &ctime, &sampled, &off, &line, &headLen, &headHash, &anchorLen, &anchorHash, &contentHash, &hashState, &st.CursorState, &report)
	if err != nil {
		return st, err
	}
	if report.Valid {
		st.Extraction = &transcript.ExtractionCheckpoint{}
		if err := json.Unmarshal([]byte(report.String), st.Extraction); err != nil {
			return st, err
		}
	}
	st.Source.Agent = transcript.Agent(agent)
	st.Source.StorageKind = transcript.StorageKind(kind)
	st.Source.SessionKey = sessionKey.String
	st.Source.FileID = parseFileID(fileID)
	if off.Valid {
		wm := &transcript.Watermark{
			Identity:  transcript.Identity{ID: transcript.FileID{Dev: uint64(dev.Int64), Ino: uint64(ino.Int64)}, Size: size.Int64, CTime: ctime.Int64},
			SampledAt: sampled.Int64, Offset: off.Int64, LineNo: line.Int64, HeadLen: headLen.Int64, AnchorLen: anchorLen.Int64,
		}
		copy(wm.HeadHash[:], headHash)
		copy(wm.AnchorSum[:], anchorHash)
		if len(contentHash) == 32 && len(hashState) > 0 {
			copy(wm.ContentHash[:], contentHash)
			wm.HashState = hashState
		}
		st.Watermark = wm
	}
	return st, nil
}

// ListSources returns every source row of this device with its watermark,
// for an indexer loading its gate state at startup. With agent set, only
// that agent's sources; with fileID set, only sources of that identity.
// Cursor state is left out.
func (s *Store) ListSources(ctx context.Context, agent transcript.Agent, fileID string) ([]SourceState, error) {
	q, args := `WHERE device_id = ?`, []any{s.opts.DeviceID}
	if agent != "" {
		q, args = q+` AND agent = ?`, append(args, string(agent))
	}
	if fileID != "" {
		q, args = q+` AND file_id = ?`, append(args, fileID)
	}
	var out []SourceState
	err := s.readSources(ctx, func(ctx context.Context, db dbtx) error {
		var err error
		out, err = sourcesWith(ctx, db, sourceColsNoState, q+` ORDER BY id`, args...)
		return err
	})
	return out, err
}

// MoveSource records that a source's file moved to path (a Codex rollout
// archived from sessions/ to archived_sessions/ keeps its inode and
// session id). Rows, watermark and generation stay with the source.
func (s *Store) MoveSource(ctx context.Context, id int64, path string) error {
	return s.write(ctx, func(w *writeTx) error {
		res, err := w.exec(`UPDATE sources SET path = ? WHERE id = ?`, path, id)
		if err != nil {
			return err
		}
		return mustAffect(res, "source", id)
	})
}

// CompanionSizes returns sizes for companions with an owner. Old unlinked
// rows must pass through discovery/indexing again to recover their ownership.
func (s *Store) CompanionSizes(ctx context.Context) (map[string]int64, error) {
	rows, err := s.rdb.QueryContext(ctx, `SELECT p.path, p.size FROM companions p
		JOIN conversations c ON c.id=p.conversation_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var p string
		var n int64
		if err := rows.Scan(&p, &n); err != nil {
			return nil, err
		}
		out[p] = n
	}
	return out, rows.Err()
}

func parseFileID(s string) transcript.FileID {
	var id transcript.FileID
	var dev, ino uint64
	var i int
	for i = 0; i < len(s) && s[i] != ':'; i++ {
		dev = dev*10 + uint64(s[i]-'0')
	}
	for i++; i < len(s); i++ {
		ino = ino*10 + uint64(s[i]-'0')
	}
	id.Dev, id.Ino = dev, ino
	return id
}

// SaveWatermark records the source's watermark and parser cursor state.
// ApplyBatch can do the same atomically with the rows it writes.
func (s *Store) SaveWatermark(ctx context.Context, sourceID int64, wm transcript.Watermark, cursorState []byte) error {
	return s.send(ctx, saveWatermarkRequest(ctx, sourceID, wm, cursorState))
}

func saveWatermarkRequest(ctx context.Context, sourceID int64, wm transcript.Watermark, cursorState []byte) writeReq {
	return writeReq{ctx: ctx, done: make(chan error, 1), projection: projectionPreserveWatermark, fn: func(w *writeTx) error {
		return w.saveWatermark(sourceID, &wm, cursorState)
	}}
}

func (w *writeTx) saveWatermark(sourceID int64, wm *transcript.Watermark, state []byte) error {
	var contentHash, hashState any
	if len(wm.HashState) > 0 {
		contentHash = wm.ContentHash[:]
		hashState = wm.HashState
	}
	res, err := w.exec(`UPDATE sources SET wm_dev = ?, wm_ino = ?, wm_size = ?, wm_ctime = ?, wm_sampled_at = ?,
		wm_offset = ?, wm_line_no = ?, wm_head_len = ?, wm_head_hash = ?, wm_anchor_len = ?, wm_anchor_hash = ?,
		wm_content_hash = ?, wm_hash_state = ?, cursor_state = ?
		WHERE id = ?`,
		int64(wm.Identity.ID.Dev), int64(wm.Identity.ID.Ino), wm.Identity.Size, wm.Identity.CTime, wm.SampledAt,
		wm.Offset, wm.LineNo, wm.HeadLen, wm.HeadHash[:], wm.AnchorLen, wm.AnchorSum[:],
		contentHash, hashState, state, sourceID)
	if err != nil {
		return err
	}
	return mustAffect(res, "source", sourceID)
}

// StartGeneration records generation g of the source and makes it current.
// Rows written afterwards carry it as source_generation; SupersedeAbsent
// then retires rows of earlier generations that the new one did not touch.
func (s *Store) StartGeneration(ctx context.Context, sourceID int64, g transcript.Generation, reason string) error {
	return s.send(ctx, startGenerationRequest(ctx, sourceID, g, reason))
}

// Only the public metadata write preserves checkpoints. ApplyBatch.NewGeneration
// keeps its separate reparse invalidation before calling startGeneration.
func startGenerationRequest(ctx context.Context, sourceID int64, g transcript.Generation, reason string) writeReq {
	return writeReq{ctx: ctx, done: make(chan error, 1), projection: projectionPreserveStartGeneration, fn: func(w *writeTx) error {
		return w.startGeneration(sourceID, &g, reason)
	}}
}

func (w *writeTx) startGeneration(sourceID int64, g *transcript.Generation, reason string) error {
	captured := g.CapturedAt
	if captured.IsZero() {
		captured = time.Now()
	}
	if _, err := w.exec(`INSERT INTO generations (source_id, generation, size, change_time, captured_at, complete, reason)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (source_id, generation) DO UPDATE SET size = excluded.size, change_time = excluded.change_time,
		  captured_at = excluded.captured_at, complete = excluded.complete`,
		sourceID, g.Generation, g.Size, nullTime(g.ChangeTime), captured.UnixMilli(), boolInt(g.Complete), nullStr(reason)); err != nil {
		return err
	}
	res, err := w.exec(`UPDATE sources SET generation = max(generation, ?) WHERE id = ?`, g.Generation, sourceID)
	if err != nil {
		return err
	}
	return mustAffect(res, "source", sourceID)
}

// Companion is a file beside a transcript that is archived with it: a
// Claude subagent meta.json or a tool-results/ file (decision 10).
type Companion struct {
	SessionID  string // owning conversation, when known
	Agent      transcript.Agent
	SourceID   int64
	Path       string
	Kind       string // subagent_meta | tool_result | ...
	Size       int64
	ContentSHA []byte
	// MessageNativeID names the tool_result row whose preview this file's
	// text replaced, when it did.
	MessageNativeID string
}

// UpsertCompanion records a companion file keyed by path.
func (s *Store) UpsertCompanion(ctx context.Context, c Companion) error {
	return s.send(ctx, writeReq{ctx: ctx, done: make(chan error, 1), projection: projectionPreserveCompanion, fn: func(w *writeTx) error {
		var convID, msgID sql.NullInt64
		if c.SessionID != "" {
			// A companion can arrive before its transcript worker. Keep its
			// identity in a stub, as we do for messages arriving before owners.
			id, err := w.conversationID(string(c.Agent), c.SessionID, c.SourceID)
			if err != nil {
				return err
			}
			convID = sql.NullInt64{Int64: id, Valid: true}
		}
		if convID.Valid && c.MessageNativeID != "" {
			row, err := w.queryRow(`SELECT id FROM messages WHERE conversation_id = ? AND native_id = ? AND superseded_by IS NULL ORDER BY part LIMIT 1`, convID.Int64, c.MessageNativeID)
			if err != nil {
				return err
			}
			if err := row.Scan(&msgID); err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		_, err := w.exec(`INSERT INTO companions (conversation_id, source_id, path, kind, size, content_sha, indexed_text, message_id, seen_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (path) DO UPDATE SET conversation_id = coalesce(excluded.conversation_id, conversation_id),
			  source_id = coalesce(excluded.source_id, source_id), kind = excluded.kind, size = excluded.size,
			  content_sha = excluded.content_sha, indexed_text = excluded.indexed_text,
			  message_id = coalesce(excluded.message_id, message_id), seen_at = excluded.seen_at`,
			convID, nullInt(c.SourceID), c.Path, c.Kind, c.Size, c.ContentSHA, boolInt(msgID.Valid), msgID, time.Now().UnixMilli())
		return err
	}})
}

// PurgeUnlinkedCompanion removes only orphan metadata at an exact path.
// The caller must establish the path's policy scope and commit any required
// historical provenance before deleting this evidence. Linked companions are
// removed by PurgeConversation instead.
func (s *Store) PurgeUnlinkedCompanion(ctx context.Context, path string) error {
	return s.write(ctx, func(w *writeTx) error {
		_, err := w.exec(`DELETE FROM companions WHERE path=?
			AND NOT EXISTS (SELECT 1 FROM conversations c WHERE c.id=companions.conversation_id)`, path)
		return err
	})
}

func mustAffect(res sql.Result, what string, id int64) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return &NotFoundError{What: what, ID: id}
	}
	return nil
}

// NotFoundError reports a missing row.
type NotFoundError struct {
	What string
	ID   int64
}

func (e *NotFoundError) Error() string { return "localindex: no " + e.What + " with id " + itoa(e.ID) }

// CompanionDigest returns the stored content hash, including writes still in
// the writer transaction. A missing companion or an absent hash returns nil.
func (s *Store) CompanionDigest(ctx context.Context, path string) ([]byte, error) {
	var digest []byte
	err := s.readSources(ctx, func(ctx context.Context, q dbtx) error {
		err := q.QueryRowContext(ctx, `SELECT content_sha FROM companions WHERE path = ?`, path).Scan(&digest)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	})
	return digest, err
}

// SessionHasEvidence reports captured evidence predating app scope proof.
// Parsing can commit message batches before saving the source watermark;
// orphaned sessions can have only companion files. The device-sync store can
// capture bytes before extraction creates index rows. All count as evidence.
func (s *Store) SessionHasEvidence(ctx context.Context, agent transcript.Agent, session string) (bool, error) {
	var have bool
	err := s.readSources(ctx, func(ctx context.Context, q dbtx) error {
		if err := q.QueryRowContext(ctx, `SELECT
   EXISTS(SELECT 1 FROM sources WHERE device_id=? AND agent=? AND session_key=?
     AND (wm_size>0 OR wm_offset>0
       OR EXISTS(SELECT 1 FROM generations g WHERE g.source_id=sources.id AND g.size>0)))
   OR EXISTS(SELECT 1 FROM conversations c WHERE c.device_id=? AND c.agent=? AND c.session_id=?
     AND (EXISTS(SELECT 1 FROM messages m WHERE m.conversation_id=c.id)
       OR EXISTS(SELECT 1 FROM companions p WHERE p.conversation_id=c.id AND p.size>0)))
   OR EXISTS(SELECT 1 FROM companions p JOIN sources src ON src.id=p.source_id
     WHERE src.device_id=? AND src.agent=? AND src.session_key=? AND p.size>0)`,
			s.opts.DeviceID, string(agent), session, s.opts.DeviceID, string(agent), session,
			s.opts.DeviceID, string(agent), session).Scan(&have); err != nil {
			return err
		}
		if have {
			return nil
		}
		// The sync tables are optional and share this device-bound database.
		// Check existence before referring to them; older/read-only index files
		// need not have initialized the scheduler store.
		var tables int
		if err := q.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('devsync_sources','devsync_gens')`).Scan(&tables); err != nil {
			return err
		}
		if tables == 0 {
			return nil
		}
		if tables != 2 {
			return fmt.Errorf("localindex: incomplete device sync evidence schema")
		}
		// Do not restrict to the current generation: earlier, closed, lost or
		// acknowledged captures still prove evidence existed before scope proof.
		if err := q.QueryRowContext(ctx, `SELECT EXISTS(
  SELECT 1 FROM devsync_sources src JOIN devsync_gens g ON g.source_id=src.id
  WHERE g.size>0
    AND json_extract(src.spec,'$.Agent')=?
    AND json_extract(src.spec,'$.SessionKey')=?)`, string(agent), session).Scan(&have); err != nil {
			return err
		}
		if have || agent != transcript.AgentClaude {
			return nil
		}
		id, err := uuid.Parse(session)
		if err != nil || id == uuid.Nil || id.String() != strings.ToLower(session) {
			return nil
		}
		filename := id.String() + ".jsonl"
		// Historical raw capture APIs could omit SessionKey. Restriction-only
		// fallback uses native Claude provenance plus an exact UUID basename;
		// explicit conflicting keys, exports and non-native parsers never infer
		// identity. The scheduler's row path, not spec.Path, is authoritative.
		return q.QueryRowContext(ctx, `SELECT EXISTS(
  SELECT 1 FROM devsync_sources src JOIN devsync_gens g ON g.source_id=src.id
  WHERE g.size>0
    AND json_extract(src.spec,'$.Agent')=?
    AND coalesce(json_extract(src.spec,'$.SessionKey'),'')=''
    AND substr(json_extract(src.spec,'$.Parser'),1,7)='claude@'
    AND length(json_extract(src.spec,'$.Parser'))>7
    AND coalesce(json_extract(src.spec,'$.Export'),0)=0
    AND (
      (json_extract(src.spec,'$.StorageKind')=?
       AND (lower(src.path)=? OR substr(lower(src.path),-(length(?)+1))='/'||?))
      OR (json_extract(src.spec,'$.StorageKind')=?
       AND (lower(json_extract(src.spec,'$.Parent'))=?
         OR substr(lower(json_extract(src.spec,'$.Parent')),-(length(?)+1))='/'||?))
    ))`, string(agent), string(transcript.StorageJSONLAppend), filename, filename, filename,
			string(transcript.StorageCompanion), filename, filename, filename).Scan(&have)
	})
	return have, err
}

// CapturedClaudeChildren returns restriction-only native child identities with
// historical bytes under a verified parent UUID in configured projects roots.
// The exact native path ancestry supplies the relation, never a global child-ID
// lookup. Missing files are allowed because prior captures outlive their paths.
func (s *Store) CapturedClaudeChildren(ctx context.Context, roots []string, parent string) ([]string, error) {
	children, err := s.CapturedClaudeChildrenForParents(ctx, map[string][]string{parent: roots})
	return children[parent], err
}

// CapturedClaudeChildrenForParents scans retained native evidence once for all
// verified parents. Roots remain bound to each requested parent; a matching
// path can restrict every verified family that actually contains it. Returned
// keys preserve the input spelling. No transcript or companion content is read.
func (s *Store) CapturedClaudeChildrenForParents(ctx context.Context, parents map[string][]string) (map[string][]string, error) {
	byRoot := map[string]map[string][]string{}
	seen := map[string]map[string]bool{}
	for parent, roots := range parents {
		id, err := uuid.Parse(parent)
		if err != nil || id == uuid.Nil || id.String() != strings.ToLower(parent) {
			continue
		}
		seen[parent] = map[string]bool{}
		for _, root := range roots {
			if !filepath.IsAbs(root) {
				continue
			}
			root = filepath.Clean(root)
			if byRoot[root] == nil {
				byRoot[root] = map[string][]string{}
			}
			byRoot[root][id.String()] = append(byRoot[root][id.String()], parent)
		}
	}
	// Valid parents retain schema-error reporting even when their configured
	// roots are unavailable. A failed evidence read must still hold sharing.
	if len(seen) == 0 {
		return nil, nil
	}
	type rootRequests struct {
		root     string
		requests map[string][]string
	}
	roots := make([]rootRequests, 0, len(byRoot))
	for root, requests := range byRoot {
		roots = append(roots, rootRequests{root: root, requests: requests})
	}
	err := s.readSources(ctx, func(ctx context.Context, q dbtx) error {
		read := func(query string, args ...any) error {
			rows, err := q.QueryContext(ctx, query, args...)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var path, key string
				if err := rows.Scan(&path, &key); err != nil {
					return err
				}
				cleanPath := cleanPathFast(path)
				for _, rr := range roots {
					// Check the separator without allocating root+separator for every row and root.
					if rr.root != string(filepath.Separator) && (len(cleanPath) <= len(rr.root) || !strings.HasPrefix(cleanPath, rr.root) || cleanPath[len(rr.root)] != byte(filepath.Separator)) {
						continue
					}
					parent, child := capturedClaudeChildAtRoot(rr.root, cleanPath, key)
					if child == "" {
						continue
					}
					for _, request := range rr.requests[parent] {
						seen[request][child] = true
					}
				}
			}
			return rows.Err()
		}
		// Cleaning can remove path components but cannot invent a subagents
		// component. Reject ordinary parent paths before correlated historical
		// evidence checks, which can scan unindexed companion/conversation rows.
		if err := read(`SELECT src.path,coalesce(src.session_key,'') FROM sources src
 WHERE src.device_id=? AND src.agent=? AND src.storage_kind=?
   AND substr(src.parser,1,7)='claude@' AND length(src.parser)>7
   AND instr(src.path,'subagents')>0
   AND (src.wm_size>0 OR src.wm_offset>0
     OR EXISTS(SELECT 1 FROM generations g WHERE g.source_id=src.id AND g.size>0)
     OR EXISTS(SELECT 1 FROM messages m WHERE m.source_id=src.id)
     OR EXISTS(SELECT 1 FROM companions c WHERE c.source_id=src.id AND c.size>0)
     OR EXISTS(SELECT 1 FROM companions p JOIN conversations c ON c.id=p.conversation_id
       WHERE c.source_id=src.id AND c.device_id=src.device_id AND c.agent=src.agent AND p.size>0))`, s.opts.DeviceID, string(transcript.AgentClaude), string(transcript.StorageJSONLAppend)); err != nil {
			return err
		}
		var tables int
		if err := q.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('devsync_sources','devsync_gens')`).Scan(&tables); err != nil {
			return err
		}
		if tables == 0 {
			return nil
		}
		if tables != 2 {
			return fmt.Errorf("localindex: incomplete device sync evidence schema")
		}
		return read(capturedClaudeChildrenDevsyncSQL, string(transcript.StorageCompanion), string(transcript.AgentClaude), string(transcript.StorageJSONLAppend), string(transcript.StorageCompanion))
	})
	out := make(map[string][]string, len(seen))
	for parent, children := range seen {
		for child := range children {
			out[parent] = append(out[parent], child)
		}
		sort.Strings(out[parent])
	}
	return out, err
}

const capturedClaudeChildrenDevsyncSQL = `SELECT CASE WHEN json_extract(src.spec,'$.StorageKind')=? THEN coalesce(json_extract(src.spec,'$.Parent'),'') ELSE src.path END,
 coalesce(json_extract(src.spec,'$.SessionKey'),'')
 FROM devsync_sources src
 WHERE (instr(src.path,'subagents')>0 OR instr(src.spec,'subagents')>0 OR instr(replace(src.spec,'\u0000',''),'\u')>0 OR NOT json_valid(src.spec))
   AND json_extract(src.spec,'$.Agent')=?
   AND json_extract(src.spec,'$.StorageKind') IN (?,?)
   AND substr(json_extract(src.spec,'$.Parser'),1,7)='claude@' AND length(json_extract(src.spec,'$.Parser'))>7
   AND coalesce(json_extract(src.spec,'$.Export'),0)=0
   AND EXISTS(SELECT 1 FROM devsync_gens g WHERE g.source_id=src.id AND g.size>0)`

func capturedClaudeChild(roots []string, parent, path, key string) string {
	for _, root := range roots {
		p, child := capturedClaudeChildAtRoot(root, path, key)
		if p == parent && child != "" {
			return child
		}
	}
	return ""
}

func cleanPathFast(p string) string {
	if filepath.Separator == '/' && len(p) > 0 && p[0] == '/' &&
		(len(p) == 1 || p[len(p)-1] != '/') &&
		!strings.Contains(p, "//") &&
		!strings.Contains(p, "/./") &&
		!strings.Contains(p, "/../") &&
		!strings.HasSuffix(p, "/.") &&
		!strings.HasSuffix(p, "/..") {
		return p
	}
	return filepath.Clean(p)
}

func lowerASCIIFast(s string) string {
	for i := 0; i < len(s); i++ {
		if b := s[i]; b >= 'A' && b <= 'Z' {
			return strings.ToLower(s)
		}
	}
	return s
}

func capturedClaudeChildAtRoot(root, path, key string) (string, string) {
	if !filepath.IsAbs(root) || !filepath.IsAbs(path) {
		return "", ""
	}
	if filepath.Separator == '/' {
		root = cleanPathFast(root)
		path = cleanPathFast(path)
		var rel string
		if root == "/" {
			if len(path) <= 1 {
				return "", ""
			}
			rel = path[1:]
		} else {
			if len(path) <= len(root) || !strings.HasPrefix(path, root) || path[len(root)] != '/' {
				return "", ""
			}
			rel = path[len(root)+1:]
		}
		i1 := strings.IndexByte(rel, '/')
		if i1 <= 0 || rel[:i1] == ".." {
			return "", ""
		}
		rest1 := rel[i1+1:]
		i2 := strings.IndexByte(rest1, '/')
		if i2 <= 0 {
			return "", ""
		}
		parentRaw := rest1[:i2]
		rest2 := rest1[i2+1:]
		i3 := strings.IndexByte(rest2, '/')
		if i3 <= 0 || rest2[:i3] != "subagents" {
			return "", ""
		}
		rest3 := rest2[i3+1:]
		if len(rest3) == 0 {
			return "", ""
		}
		name := rest3
		if last := strings.LastIndexByte(rest3, '/'); last >= 0 {
			name = rest3[last+1:]
		}
		if !strings.HasPrefix(name, "agent-") || !strings.HasSuffix(name, ".jsonl") {
			return "", ""
		}
		child := name[:len(name)-len(".jsonl")]
		if child == "agent-" || (key != "" && key != child) {
			return "", ""
		}
		return lowerASCIIFast(parentRaw), child
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return "", ""
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) < 4 || parts[0] == ".." || parts[2] != "subagents" {
		return "", ""
	}
	name := parts[len(parts)-1]
	if !strings.HasPrefix(name, "agent-") || !strings.HasSuffix(name, ".jsonl") {
		return "", ""
	}
	child := strings.TrimSuffix(name, ".jsonl")
	if child == "agent-" || key != "" && key != child {
		return "", ""
	}
	return strings.ToLower(parts[1]), child
}
