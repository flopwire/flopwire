package agent

// Presence for the message bus (notes/message-bus/plan.md §4): the device's
// live sessions with their harness, repo, branch, and busy or idle.
//
// The bus uses recent activity (local.MarkLive) or confirmed evidence that
// the harness holds the session open. Historical `sessions` retains its
// recency cap; bus presence keeps confirmed holders until real end.
// Uncertain registry evidence remains bounded by local.LiveCap.
// The harness evidence is read here, read-only:
//
//   - Claude Code: <claude config dir>/sessions/<pid>.json whose pid runs
//     and started when procStart says (a reused pid does not count). Its
//     registry status supplies turn state when parent-hook evidence is
//     unavailable; a witnessed parent Stop overrides background activity.
//   - Codex: a running Codex holds the flock on
//     thread-writer-locks/<thread>.lock (codexWriter probes it as Codex's
//     own cleanup does, under its coordination lock). The file outlives
//     the writer; a released lock is not held. When the probe cannot tell,
//     the file's existence counts, as before. Busy or idle is the
//     rollout's last task event: task_started (busy), task_complete or
//     turn_aborted (idle).
//   - Devin: session_locks/<session>.lock names a running process named
//     devin, and the session passes the per-session checks of
//     devinRegistry (one process can hold several sessions). Lock files
//     outlive their sessions, so a Devin session is live only on that
//     evidence, however recently it wrote. Busy or idle is the session's
//     last hook event (hookTurns): Devin's store has no read-only signal
//     that a turn runs, only one that it was interrupted (devinTurnBusy).
//   - opencode: the Flopwire plugin keeps <config dir>/opencode/<pid>.json
//     per opencode process, naming the process's start and its top-level
//     sessions (never a subagent's). A file whose pid runs a process named
//     opencode that started by then holds its sessions; any other file's
//     sessions ended, and the agent removes a dead pid's file. While the plugin is installed (the directory
//     exists), an opencode session is live only on that evidence. Busy or
//     idle is the session's last plugin event (hookTurns).
//   - Antigravity CLI: a running agy process keeps the conversation's
//     presence lock open. The file persists after agy exits, so only an
//     observed holder counts. Busy or idle comes from invocation and
//     fully idle Stop hook events (hookTurns).
//
// A session that ended is not live (devicebus.Observe, End): its
// registry entry names a process that is gone (a Claude session file of a
// dead or reused pid, a released writer lock, a Devin lock of a dead
// or non-devin pid), an entry it had is missing for a second, or its
// SessionEnd hook ran. Idleness never ends a session.
//
// A session the path rules keep off the server is marked Withheld: the
// poll does not report it (devicebus).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/flopwire/flopwire/internal/devicebus"
	"github.com/flopwire/flopwire/internal/fsprobe"
	"github.com/flopwire/flopwire/internal/localindex"
	"github.com/flopwire/flopwire/internal/pathpolicy"
	"github.com/flopwire/flopwire/internal/redact"
	"github.com/flopwire/flopwire/internal/retrieval/format"
	"github.com/flopwire/flopwire/internal/retrieval/local"
	"github.com/flopwire/flopwire/internal/transcript"
	"github.com/flopwire/flopwire/internal/transcript/claude"
	"github.com/flopwire/flopwire/internal/transcript/codex"
	"github.com/flopwire/flopwire/internal/transcript/devin"
)

// harnessLive is what the harness registries say: sessions held open, with
// the last write the registry knows (zero: unknown, MarkLive then uses the
// transcript's), the Claude sessions running a turn, and the evidence of
// which sessions ended (reg, for devicebus.Observe).
type harnessLive struct {
	agyHolders map[string]int
	at         map[string]time.Time
	busy       map[string]bool
	reg        devicebus.Registry
}

// procStartLayout is Claude Code's procStart: ps's lstart in UTC.
const procStartLayout = time.ANSIC

// registries reads the harness registries.
func (a *Agent) registries(ctx context.Context) harnessLive {
	h := harnessLive{at: map[string]time.Time{}, busy: map[string]bool{},
		reg: devicebus.Registry{Held: map[devicebus.Ref]devicebus.Holder{}, Read: map[string]bool{}}}
	add := func(id string, at time.Time) {
		if prev, ok := h.at[id]; !ok || at.After(prev) {
			h.at[id] = at
		}
	}
	dirRead := func(dir string) bool {
		fi, err := fsprobe.Stat(dir)
		return err == nil && fi.IsDir()
	}
	claude := string(transcript.AgentClaude)
	sessions := filepath.Join(filepath.Dir(a.cfg.ClaudeProjects), "sessions")
	h.reg.Read[claude] = dirRead(sessions)
	files, _ := fsprobe.Glob(filepath.Join(sessions, "*.json"))
	for _, f := range files {
		pid, err := strconv.Atoi(strings.TrimSuffix(filepath.Base(f), ".json"))
		if err != nil || pid <= 1 {
			continue
		}
		b, err := fsprobe.ReadFile(f)
		if err != nil {
			continue
		}
		var v struct {
			SessionID string `json:"sessionId"`
			Status    string `json:"status"`
			ProcStart string `json:"procStart"`
			UpdatedAt int64  `json:"updatedAt"`
		}
		if json.Unmarshal(b, &v) != nil || v.SessionID == "" {
			continue
		}
		ref := devicebus.Ref{Agent: claude, Session: v.SessionID}
		matches, known := a.sameProcess(pid, v.ProcStart)
		if !a.pidAlive(pid) || known && !matches {
			// The file of a process that is gone (killed: a clean exit
			// removes it), or of a pid now reused.
			h.reg.Gone = append(h.reg.Gone, ref)
			continue
		}
		var at time.Time
		if v.UpdatedAt > 0 {
			at = time.UnixMilli(v.UpdatedAt)
		}
		add(v.SessionID, at)
		h.busy[v.SessionID] = h.busy[v.SessionID] || v.Status == "busy"
		if !known {
			h.reg.Unknown = append(h.reg.Unknown, ref)
			continue
		}
		started, _ := a.procStart(pid)
		h.reg.Held[ref] = devicebus.Holder{ID: fmt.Sprintf("pid:%d:%s", pid, v.ProcStart), Start: started}
	}
	codex := string(transcript.AgentCodex)
	writers := filepath.Join(a.cfg.CodexHome, "thread-writer-locks")
	h.reg.Read[codex] = dirRead(writers)
	locks, _ := fsprobe.Glob(filepath.Join(writers, "*.lock"))
	var threadLocks []string
	for _, f := range locks {
		id := strings.TrimSuffix(filepath.Base(f), ".lock")
		if id == "" || strings.HasPrefix(id, ".") {
			continue // .coordination.lock
		}
		threadLocks = append(threadLocks, f)
	}
	var lockStates map[string]int
	if a.codexWriter == nil && len(threadLocks) > 0 {
		a.codexLockMu.Lock()
		lockStates = codexWritersWithRetry(writers, threadLocks, a.codexLockRetry)
		a.codexLockMu.Unlock()
	}
	for _, f := range threadLocks {
		id := strings.TrimSuffix(filepath.Base(f), ".lock")
		ref := devicebus.Ref{Agent: codex, Session: id}
		state := lockStates[f]
		if a.codexWriter != nil {
			state = a.codexWriter(f)
		}
		switch state {
		case codexHeld:
			add(id, time.Time{})
			h.reg.Held[ref] = devicebus.Holder{ID: "lock"}
		case codexReleased:
			h.reg.Gone = append(h.reg.Gone, ref)
		default:
			// Unknown this time: live as the file's existence says, and
			// neither held nor ended for Observe.
			add(id, time.Time{})
			h.reg.Unknown = append(h.reg.Unknown, ref)
		}
	}
	if a.devin.path != "" {
		a.devinRegistry(&h, add, dirRead)
	}
	if a.cfg.AntigravityRoot != "" {
		agy := string(transcript.AgentAntigravity)
		holdersFn := a.antigravityPresence.Holders
		if a.antigravityHolders != nil {
			holdersFn = a.antigravityHolders
		}
		holders, read := holdersFn(ctx, a.cfg.AntigravityRoot)
		h.reg.Read[agy] = read
		h.agyHolders = holders
		if read {
			for id, pid := range holders {
				ref := devicebus.Ref{Agent: agy, Session: id}
				var start time.Time
				if pid > 1 && filepath.Base(a.procName(pid)) == "agy" {
					start, _ = a.procStart(pid)
				}
				if start.IsZero() {
					h.reg.Unknown = append(h.reg.Unknown, ref)
					continue
				}
				add(id, time.Time{})
				h.reg.Held[ref] = devicebus.Holder{ID: fmt.Sprintf("pid:%d:%d", pid, start.UnixNano()), Start: start}
			}
		}
	}
	if dir := a.cfg.OpencodeRegistry; dir != "" && a.opencode.path != "" {
		oc := string(transcript.AgentOpencode)
		h.reg.Read[oc] = dirRead(dir)
		files, _ := fsprobe.Glob(filepath.Join(dir, "*.json"))
		for _, f := range files {
			pid, err := strconv.Atoi(strings.TrimSuffix(filepath.Base(f), ".json"))
			if err != nil || pid <= 1 {
				continue
			}
			b, err := fsprobe.ReadFile(f)
			if err != nil {
				continue
			}
			var v struct {
				Started  int64    `json:"started"` // unix ms
				Sessions []string `json:"sessions"`
			}
			if json.Unmarshal(b, &v) != nil {
				continue
			}
			running := a.pidAlive(pid)
			if !running {
				// A dead pid's file (opencode killed by a signal skips the
				// plugin's cleanup) is removed; its sessions end below.
				_ = os.Remove(f)
			}
			name := a.procName(pid)
			matches, known := a.startedAt(pid, v.Started)
			alive := running && (name == "" || local.IsOpencodeProcess(name)) && (!known || matches)
			for _, id := range v.Sessions {
				if id == "" {
					continue
				}
				ref := devicebus.Ref{Agent: oc, Session: id}
				if !alive {
					h.reg.Gone = append(h.reg.Gone, ref) // a dead pid, or reused by another program
					continue
				}
				add(id, time.Time{})
				if !known || name == "" {
					h.reg.Unknown = append(h.reg.Unknown, ref)
					continue
				}
				h.reg.Held[ref] = devicebus.Holder{ID: fmt.Sprintf("pid:%d", pid), Start: time.UnixMilli(v.Started)}
			}
		}
	}
	return h
}

// devinRegistry reads Devin's session locks into h. A lock is the
// session's own evidence; its pid alone is not: one `devin acp` process
// can hold several sessions (an ACP client's session/new), each with a
// lock naming it, and a session it deleted (session/delete, `devin rm`)
// keeps its lock file. So a session is held when its lock names a running
// devin that started by the time the lock was written (a later devin on a
// reused pid is not the writer), the store still has the session, and,
// when the process is named by more than one lock, the process holds the
// session's lock file open (Devin closes it when it lets the session go).
// A session that fails only these per-session checks is left out of Held
// rather than reported Gone: the bus ends a session missing from two reads
// EndDebounce apart, and a session Devin has not stored yet is not marked
// ended. What cannot be read leaves the lifecycle unknown and presence bounded
// by recency, without reporting a session end.
func (a *Agent) devinRegistry(h *harnessLive, add func(string, time.Time), dirRead func(string) bool) {
	harness := string(transcript.AgentDevin)
	dir := filepath.Join(filepath.Dir(a.devin.path), "session_locks")
	h.reg.Read[harness] = dirRead(dir)
	locks, _ := fsprobe.Glob(filepath.Join(dir, "*.lock"))
	type held struct {
		pid     int
		started time.Time
		unknown bool
	}
	cand := map[string]held{}
	perPid := map[int][]string{}
	for _, f := range locks {
		id := strings.TrimSuffix(filepath.Base(f), ".lock")
		ref := devicebus.Ref{Agent: harness, Session: id}
		b, err := fsprobe.ReadFile(f)
		if err != nil {
			h.reg.Unknown = append(h.reg.Unknown, ref)
			continue
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil || pid <= 1 {
			h.reg.Unknown = append(h.reg.Unknown, ref)
			continue
		}
		name := a.procName(pid)
		if !a.pidAlive(pid) || name != "" && !local.IsDevinProcess(name) {
			h.reg.Gone = append(h.reg.Gone, ref) // a dead pid, or reused by another program
			continue
		}
		started, ok := a.procStart(pid)
		fi, statErr := fsprobe.Stat(f)
		if ok && statErr == nil && started.Sub(fi.ModTime()) > 2*time.Second {
			h.reg.Gone = append(h.reg.Gone, ref) // a devin that started after the lock was written
			continue
		}
		cand[id] = held{pid: pid, started: started, unknown: !ok || started.IsZero() || statErr != nil || name == ""}
		perPid[pid] = append(perPid[pid], id)
	}
	ids := make([]string, 0, len(cand))
	for id := range cand {
		ids = append(ids, id)
	}
	ctx, cancel := context.WithTimeout(context.Background(), devinStoreBudget)
	inStore, err := devin.Sessions(ctx, a.devin.path, ids)
	cancel()
	if err != nil {
		inStore = nil // unknown: retain lifecycle, bounded presence
	}
	// lsof can be slow or missing: one budget bounds the reads, and a pid
	// not read by then is unknown.
	octx, ocancel := context.WithTimeout(context.Background(), devinOpenFilesBudget)
	defer ocancel()
	for pid, sids := range perPid {
		if len(sids) < 2 {
			continue
		}
		files := a.openFiles(octx, pid)
		if len(files) == 0 {
			for _, id := range sids {
				c := cand[id]
				c.unknown = true
				cand[id] = c
			}
			continue // unknown
		}
		open := map[string]bool{}
		for _, f := range files {
			if filepath.Base(filepath.Dir(f)) == "session_locks" && strings.HasSuffix(f, ".lock") {
				open[strings.TrimSuffix(filepath.Base(f), ".lock")] = true
			}
		}
		for _, id := range sids {
			if !open[id] {
				delete(cand, id) // the process let it go
			}
		}
	}
	for id, c := range cand {
		if inStore != nil && !inStore[id] {
			continue // deleted from Devin
		}
		add(id, time.Time{})
		if c.unknown || inStore == nil {
			h.reg.Unknown = append(h.reg.Unknown, devicebus.Ref{Agent: harness, Session: id})
			continue
		}
		h.reg.Held[devicebus.Ref{Agent: harness, Session: id}] = devicebus.Holder{ID: fmt.Sprintf("pid:%d", c.pid), Start: c.started}
	}
}

// devinOpenFilesBudget bounds the open-file reads (lsof, about 30 ms a
// process) of one presence check, well inside its 2s tick.
const devinOpenFilesBudget = 500 * time.Millisecond

// devinStoreBudget bounds each read of Devin's store for presence.
const devinStoreBudget = 200 * time.Millisecond

// devinTurnBusy is a Devin session's busy or idle: its last hook event
// (hookTurns), unless the store shows the turn interrupted since that
// event's hook started. Devin fires no Stop for an interrupted turn.
func (a *Agent) devinTurnBusy(ctx context.Context, session string) bool {
	busy, start := a.hookBusy(transcript.AgentDevin, session)
	if !busy || a.devin.path == "" {
		return busy
	}
	ctx, cancel := context.WithTimeout(ctx, devinStoreBudget)
	defer cancel()
	stopped, err := devin.InterruptedSince(ctx, a.devin.path, session, start)
	if err != nil {
		a.log.Debug("agent: devin interrupt", "session", session, "err", err)
		return true
	}
	if stopped {
		a.hookTurnEnded(transcript.AgentDevin, session, start)
		return false
	}
	return true
}

// startedAt compares the process start to the plugin's timeOrigin. The
// worker can start later than its process. Missing proof remains unknown.
func (a *Agent) startedAt(pid int, ms int64) (matches, known bool) {
	started, ok := a.procStart(pid)
	if ms <= 0 || !ok || started.IsZero() {
		return false, false
	}
	return started.Sub(time.UnixMilli(ms)) < 2*time.Second, true
}

// sameProcess compares a known process start to Claude's procStart,
// within 2s, read as UTC or local time. Missing proof remains unknown.
func (a *Agent) sameProcess(pid int, procStart string) (matches, known bool) {
	started, ok := a.procStart(pid)
	if procStart == "" || !ok || started.IsZero() {
		return false, false
	}
	for _, loc := range []*time.Location{time.UTC, time.Local} {
		if t, err := time.ParseInLocation(procStartLayout, procStart, loc); err == nil {
			known = true
			if d := started.Sub(t); d > -2*time.Second && d < 2*time.Second {
				return true, true
			}
		}
	}
	return false, known
}

// rolloutState caches codexTurnState by the file's size and change time:
// presence is checked every two seconds and most rollouts did not move.
type rolloutState struct {
	mu sync.Mutex
	m  map[string]rolloutBusy
}

type rolloutBusy struct {
	size      int64
	mod       time.Time
	offset    int64 // byte offset immediately after the last '\n' scanned
	busy      bool
	idleSince time.Time
}

// busy reports whether path is mid-turn, read again only when the file changed.
// keep names the paths still live; the rest are forgotten.
func (r *rolloutState) busy(path string, keep map[string]bool) bool {
	b, _ := r.state(path, keep)
	return b
}

// state returns codexTurnState for path, reading only newly appended bytes
// when the rollout grew since the previous check.
func (r *rolloutState) state(path string, keep map[string]bool) (bool, time.Time) {
	fi, err := fsprobe.Stat(path)
	if err != nil {
		r.mu.Lock()
		delete(r.m, path)
		r.mu.Unlock()
		return false, time.Time{}
	}
	r.mu.Lock()
	for p := range r.m {
		if !keep[p] {
			delete(r.m, p)
		}
	}
	c, ok := r.m[path]
	r.mu.Unlock()
	if ok && c.size == fi.Size() && c.mod.Equal(fi.ModTime()) {
		return c.busy, c.idleSince
	}
	var b bool
	var idle time.Time
	var found, fullScan, readOK bool
	var completeEnd int64
	if ok && fi.Size() > c.size {
		b, idle, found, fullScan, completeEnd, readOK = codexTurnStateRange(path, c.offset)
		if !readOK {
			return c.busy, c.idleSince
		}
		if !found && !fullScan {
			b, idle = c.busy, c.idleSince
		}
	} else {
		b, idle, _, _, completeEnd, readOK = codexTurnStateRange(path, 0)
		if !readOK {
			return false, time.Time{}
		}
	}
	r.mu.Lock()
	if r.m == nil {
		r.m = map[string]rolloutBusy{}
	}
	r.m[path] = rolloutBusy{size: fi.Size(), mod: fi.ModTime(), offset: completeEnd, busy: b, idleSince: idle}
	r.mu.Unlock()
	return b, idle
}

// codexTurnState scans backward from EOF for a rollout's last task event: a
// turn is running after task_started until task_complete or turn_aborted.
func codexTurnState(path string) (bool, time.Time) {
	b, idle, _, _, _, _ := codexTurnStateRange(path, 0)
	return b, idle
}

func parseCodexTaskEvent(line []byte) (busy bool, idle time.Time, ok bool) {
	if !bytes.Contains(line, []byte(`"event_msg"`)) {
		return false, time.Time{}, false
	}
	var rec struct {
		Timestamp time.Time `json:"timestamp"`
		Type      string    `json:"type"`
		Payload   struct {
			Type string `json:"type"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &rec) != nil || rec.Type != "event_msg" {
		return false, time.Time{}, false
	}
	switch rec.Payload.Type {
	case "task_started":
		return true, time.Time{}, true
	case "task_complete", "turn_aborted":
		return false, rec.Timestamp, true
	}
	return false, time.Time{}, false
}

// codexTurnStateRange walks backward from EOF to minOff in 256 KiB chunks,
// stopping at the rightmost complete task event.
func codexTurnStateRange(path string, minOff int64) (busy bool, idle time.Time, found, fullScan bool, completeEnd int64, ok bool) {
	const (
		chunkSize = 256 << 10
		maxLine   = 1 << 20
	)
	f, err := fsprobe.Open(path)
	if err != nil {
		return false, time.Time{}, false, minOff == 0, minOff, false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return false, time.Time{}, false, minOff == 0, minOff, false
	}
	size := fi.Size()
	if minOff > 0 {
		if minOff > size {
			minOff = 0
		} else {
			var prev [1]byte
			if _, err := f.ReadAt(prev[:], minOff-1); err != nil || prev[0] != '\n' {
				minOff = 0
			}
		}
	}
	fullScan = minOff == 0
	if size <= minOff {
		return false, time.Time{}, false, fullScan, minOff, true
	}

	buf := make([]byte, chunkSize)
	var carry []byte
	oversized := false
	sawNewline := false
	completeEnd = minOff

	prependCarry := func(seg []byte) {
		if oversized || len(seg) == 0 {
			return
		}
		if len(seg)+len(carry) > maxLine {
			oversized = true
			carry = carry[:0]
			return
		}
		combined := make([]byte, len(seg)+len(carry))
		copy(combined, seg)
		copy(combined[len(seg):], carry)
		carry = combined
	}

	for pos := size; pos > minOff; {
		start := max(pos-chunkSize, minOff)
		n := int(pos - start)
		if _, err := f.ReadAt(buf[:n], start); err != nil && err != io.EOF {
			return false, time.Time{}, false, fullScan, minOff, false
		}
		work := buf[:n]
		if !sawNewline {
			nl := bytes.LastIndexByte(work, '\n')
			if nl < 0 {
				pos = start
				continue
			}
			completeEnd = start + int64(nl) + 1
			sawNewline = true
			work = work[:nl]
		}
		end := len(work)
		for end > 0 {
			nl := bytes.LastIndexByte(work[:end], '\n')
			if nl < 0 {
				break
			}
			seg := work[nl+1 : end]
			if !oversized {
				var line []byte
				if len(carry) == 0 {
					line = seg
				} else if len(seg)+len(carry) <= maxLine {
					line = make([]byte, len(seg)+len(carry))
					copy(line, seg)
					copy(line[len(seg):], carry)
				}
				if len(line) > 0 {
					if b, t, isTask := parseCodexTaskEvent(line); isTask {
						return b, t, true, fullScan, completeEnd, true
					}
				}
			}
			carry = carry[:0]
			oversized = false
			end = nl
		}
		if start == minOff {
			if !oversized {
				var line []byte
				if len(carry) == 0 {
					line = work[:end]
				} else if end+len(carry) <= maxLine {
					line = make([]byte, end+len(carry))
					copy(line, work[:end])
					copy(line[end:], carry)
				}
				if len(line) > 0 {
					if b, t, isTask := parseCodexTaskEvent(line); isTask {
						return b, t, true, fullScan, completeEnd, true
					}
				}
			}
			break
		}
		prependCarry(work[:end])
		pos = start
	}
	return false, time.Time{}, false, fullScan, completeEnd, true
}

// presenceSQL is every top-level session written since $1 (unix ms).
const presenceSelect = `SELECT agent, session_id, COALESCE(repo_root, cwd, ''), COALESCE(branches, ''), COALESCE(title, ''), COALESCE(last_activity_at,0)
	FROM conversations WHERE depth = 0 AND deleted_in_generation IS NULL`
const presenceSQL = presenceSelect + ` AND last_activity_at >= ?`
const heldPresenceSQL = presenceSelect + ` AND agent = ? AND session_id = ?`

// knownSQL is the top-level sessions whose id is in [$1, $2): a prefix.
const knownSQL = `SELECT agent, session_id, COALESCE(repo_root, cwd, ''), COALESCE(branches, ''), COALESCE(title, ''), COALESCE(last_activity_at, 0)
	FROM conversations WHERE depth = 0 AND deleted_in_generation IS NULL AND session_id >= ? AND session_id < ? ORDER BY session_id LIMIT 50`

func (a *Agent) sessionRows(ctx context.Context, q string, args ...any) ([]devicebus.Session, error) {
	rows, err := a.store.DB().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []devicebus.Session
	for rows.Next() {
		var s devicebus.Session
		var branches string
		var last int64
		if err := rows.Scan(&s.Agent, &s.SessionID, &s.Repo, &branches, &s.Title, &last); err != nil {
			return nil, err
		}
		var bs []string
		if json.Unmarshal([]byte(branches), &bs) == nil && len(bs) > 0 {
			s.Branch = bs[len(bs)-1]
		}
		if last > 0 {
			s.LastActive = time.UnixMilli(last)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// BusPresence lists the device's live sessions (see the file comment).
func (a *Agent) BusPresence(ctx context.Context) ([]devicebus.Session, error) {
	now := a.now()
	all, err := a.sessionRows(ctx, presenceSQL, now.Add(-local.LiveCap).UnixMilli())
	if err != nil {
		return nil, err
	}
	reg := a.registries(ctx)
	// Fetch old held sessions by exact key, rather than scanning unbounded
	// history. Uncertain locks retain the recency bound.
	seen := map[devicebus.Ref]bool{}
	for _, s := range all {
		seen[devicebus.Ref{Agent: s.Agent, Session: s.SessionID}] = true
	}
	for ref := range reg.reg.Held {
		if seen[ref] {
			continue
		}
		rows, err := a.sessionRows(ctx, heldPresenceSQL, ref.Agent, ref.Session)
		if err != nil {
			return nil, err
		}
		all = append(all, rows...)
	}
	// The bus records what the registries say and answers which sessions
	// ended (a dead or missing entry, a SessionEnd hook); they are not
	// live, however recently they wrote. Without an answer none is left
	// out: presence must not empty on a read error.
	var ended map[devicebus.Ref]bool
	if a.cfg.Bus != nil {
		if ended, err = a.cfg.Bus.Observe(ctx, reg.reg); err != nil {
			a.log.Warn("agent: ended sessions", "err", err)
		}
	}
	if a.cfg.AntigravityRoot != "" {
		hasAgy := false
		for _, s := range all {
			if s.Agent == string(transcript.AgentAntigravity) {
				if _, confirmed := reg.reg.Held[devicebus.Ref{Agent: s.Agent, Session: s.SessionID}]; confirmed {
					hasAgy = true
					break
				}
			}
		}
		if hasAgy && !a.antigravityCatalogCurrent() {
			_ = a.ensureAntigravityCatalog(ctx)
		}
	}
	paths := a.transcriptsBySession()
	var out []devicebus.Session
	rollouts := map[string]bool{}
	var agyPanes map[int]string
	agyRefreshes := 0
	for _, s := range all {
		if ended[devicebus.Ref{Agent: s.Agent, Session: s.SessionID}] {
			continue
		}
		if transcript.Agent(s.Agent) == transcript.AgentDevin {
			if _, held := reg.at[s.SessionID]; !held {
				continue // its lock is gone or names no running devin: ended
			}
		}
		_, confirmed := reg.reg.Held[devicebus.Ref{Agent: s.Agent, Session: s.SessionID}]
		if s.Agent == string(transcript.AgentAntigravity) && !confirmed {
			continue // recent transcript activity alone cannot show an agy session is open
		}
		if s.Agent == string(transcript.AgentOpencode) && reg.reg.Read[s.Agent] {
			if _, held := reg.at[s.SessionID]; !held {
				continue // no running opencode with the plugin holds it
			}
		}
		if s.Agent == string(transcript.AgentAntigravity) && confirmed {
			if agyPanes == nil {
				agyPanes = antigravityPanes(ctx)
			}
			s.WakeSupported = agyPanes[uniqueAntigravityPID(reg.agyHolders, s.SessionID)] != ""
		}
		last := s.LastActive
		info := format.ConversationInfo{SessionID: s.SessionID, LastActivityAt: &last}
		local.MarkLive(&info, reg.at, now)
		if !info.Live && !confirmed {
			continue
		}
		key := placeKey{transcript.Agent(s.Agent), s.SessionID}
		if t := paths[key]; t != nil && key.agent == transcript.AgentCodex {
			rollouts[t.path] = true
		}
		s.Withheld, s.Unplaced = a.reportState(ctx, key, paths[key])
		if key.agent == transcript.AgentAntigravity && s.Unplaced && paths[key] != nil && agyRefreshes < 2 && !a.antigravityCatalogCurrent() {
			agyRefreshes++
			_ = a.ensureAntigravityCatalog(ctx)
			s.Withheld, s.Unplaced = a.reportState(ctx, key, paths[key])
		}
		if !s.Withheld {
			s.Title = a.busTitle(ctx, s)
		}
		if p, ok := a.storedPlace(key); ok {
			s.Remote, s.Main = p.pl.Remote, p.pl.Main
		}
		out = append(out, s)
	}
	for i, s := range out {
		key := placeKey{transcript.Agent(s.Agent), s.SessionID}
		var codexIdle time.Time
		var hasCodexPath bool
		switch key.agent {
		case transcript.AgentClaude:
			out[i].Busy = a.claudeTurnBusy(s.SessionID, reg.busy[s.SessionID])
		case transcript.AgentCodex:
			if t := paths[key]; t != nil {
				out[i].Busy, codexIdle = a.rollouts.state(t.path, rollouts)
				hasCodexPath = true
			}
		case transcript.AgentDevin:
			out[i].Busy = a.devinTurnBusy(ctx, s.SessionID)
		case transcript.AgentOpencode, transcript.AgentAntigravity:
			out[i].Busy, _ = a.hookBusy(key.agent, s.SessionID)
		}
		if !out[i].Busy {
			out[i].IdleSince = a.hookIdleSince(key)
			if key.agent == transcript.AgentCodex && hasCodexPath {
				out[i].IdleSince = codexIdle
			}
			if out[i].IdleSince.After(now) {
				out[i].IdleSince = time.Time{}
			}
			out[i].IdleKnown = !out[i].IdleSince.IsZero()
		}
	}
	// Retain Stop evidence for live idle sessions; bound the hook cache by
	// the sessions we actually expose, including confirmed old holders.
	liveKeys := map[placeKey]bool{}
	for _, s := range out {
		liveKeys[placeKey{transcript.Agent(s.Agent), s.SessionID}] = true
	}
	a.turns.mu.Lock()
	for id, v := range a.turns.m {
		if read, ok := reg.reg.Read[string(id.agent)]; ok && !read {
			continue
		}
		if now.Sub(v.at) > hookBusyCap && !liveKeys[id] {
			delete(a.turns.m, id)
		}
	}
	a.turns.mu.Unlock()
	return out, nil
}

// titleCut is where the parsers cut a title taken from a message's first
// line (claude.TitleRunes, codex.TitleRunes).
const titleCut = min(claude.TitleRunes, codex.TitleRunes)

// titleLeading is how many of a session's first messages busTitle looks
// through for the one its title was cut from: Codex skips injected
// context before it.
const titleLeading = 20

type busTitleKey struct{ agent, session, title string }

// busTitle is a session's title as presence reports it to the server.
// The parsers cut a title from the first prompt's first line at titleCut
// runes, and a cut can split a secret so the redactor no longer matches
// what is left of it (issue #71). So a title that may be a cut is rebuilt
// from the line it was cut from: the whole line redacted, then cut. When
// no such line is found (the index does not hold it yet, a local
// redaction hid it, or the title came from elsewhere), the title is
// redacted and its last word, which may be the start of a secret, is
// dropped. A shorter title is no cut and is returned as it is; the bus
// redacts every title it reports (devicebus serverPresence).
func (a *Agent) busTitle(ctx context.Context, s devicebus.Session) string {
	if utf8.RuneCountInString(s.Title) < titleCut {
		return s.Title
	}
	key := busTitleKey{s.Agent, s.SessionID, s.Title}
	a.mu.Lock()
	t, ok := a.busTitles[key]
	a.mu.Unlock()
	if ok {
		return t
	}
	t = redactedCut(s.Title)
	rows, err := a.store.LeadingMessages(ctx, s.SessionID, s.Agent, titleLeading)
	if err != nil {
		return t
	}
	for _, r := range rows {
		line := strings.TrimSpace(r.Text)
		if i := strings.IndexByte(line, '\n'); i >= 0 {
			line = line[:i]
		}
		if cutTitle(line) == strings.TrimSpace(s.Title) {
			masked, _ := redact.Redact([]byte(line))
			t = cutTitle(string(masked))
			break
		}
	}
	a.mu.Lock()
	if a.busTitles == nil || len(a.busTitles) >= 1024 {
		a.busTitles = map[busTitleKey]string{}
	}
	a.busTitles[key] = t
	a.mu.Unlock()
	return t
}

// cutTitle cuts a first line as the parsers do.
func cutTitle(line string) string {
	if r := []rune(line); len(r) > titleCut {
		line = string(r[:titleCut])
	}
	return strings.TrimSpace(line)
}

// redactedCut is a cut title whose line is not at hand: redacted, less its
// last word.
func redactedCut(title string) string {
	masked, _ := redact.Redact([]byte(title))
	t := strings.TrimRightFunc(string(masked), unicode.IsSpace)
	i := strings.LastIndexFunc(t, unicode.IsSpace)
	if i < 0 {
		return ""
	}
	return strings.TrimRightFunc(t[:i], unicode.IsSpace) + " …"
}

// BusKnown lists the device's top-level sessions whose id starts with
// prefix, live or not: what a send without a server may address, and what
// the bus checks the path rules against for a session that is not live.
// Withheld is set as BusPresence sets it.
func (a *Agent) BusKnown(ctx context.Context, prefix string) ([]devicebus.Session, error) {
	out, err := a.sessionRows(ctx, knownSQL, prefix, prefix+"\U0010FFFF")
	if err != nil || len(out) == 0 {
		return out, err
	}
	paths := a.transcriptsBySession()
	for i, s := range out {
		key := placeKey{transcript.Agent(s.Agent), s.SessionID}
		out[i].Withheld, out[i].Unplaced = a.reportState(ctx, key, paths[key])
		if p, ok := a.storedPlace(key); ok {
			out[i].Remote, out[i].Main = p.pl.Remote, p.pl.Main
		}
	}
	return out, nil
}

// BusRepoKey resolves an @user send's repo to the normalized remote of
// the repository it names on this device (devicebus Config.RepoKey,
// issue #102): a path, or a name or owner/name the placements know, as
// --server --repo resolves it (local.ExpandRepo). A repository with no
// remote, or one the device does not know, keeps the repo as it is; a
// name that fits two repositories is an error. With a server, a remote
// goes only when the path rules let every checkout and remote of the
// repository reach it (local.ServerRepo, as peers --repo has it).
func (a *Agent) BusRepoKey(ctx context.Context, repo string) (string, error) {
	dirs, err := a.store.RepoDirs(ctx)
	if err != nil {
		return "", err
	}
	var r local.Repo
	if a.cfg.Bus != nil && a.cfg.Bus.Local() {
		r, err = local.ExpandRepo(repo, dirs, true)
	} else {
		pol := a.policy().pol
		r, err = local.ServerRepo(repo, dirs, func(pl pathpolicy.Placement) bool { return Uploads(pol, pl) })
	}
	remotes := r.Remotes
	if err != nil {
		return "", errors.New(strings.TrimPrefix(err.Error(), format.ErrBadRequest.Error()+": "))
	}
	if len(remotes) == 1 {
		return remotes[0], nil
	}
	return repo, nil
}

// BusWithheld names a session the path rules keep off the server that ref
// would tell the server about, "" when there is none (issue #71). ref is
// a send's archive address (SESSION/ORDINAL[:LINE], SESSION, a message id,
// /path/file.jsonl:LINE) or its recipient, a session id prefix. A prefix
// is checked against every transcript the agent tracks (subagents
// included; a denied one is never indexed, so the index cannot tell) and
// every Devin session, and any match that may not reach the server counts:
// the prefix alone could tell the server which. A path is the transcript
// it names. A ref is free text the server stores as it is, so whatever
// its form, a whole session id anywhere in it names that session, and so
// does a prefix at its start (cut at the first character no session id
// holds, as in SESSION:LINE). A message id or anything else names none.
func (a *Agent) BusWithheld(ctx context.Context, ref string) (string, error) {
	pv := a.policy()
	if pv.pol.Empty() {
		return "", nil
	}
	var pending []string
	denied := func(t *target) bool {
		if t.src.Agent != transcript.AgentAntigravity {
			return !a.uploadable(t)
		}
		withheld, unplaced := a.reportState(ctx, placeKey{t.src.Agent, t.src.SessionKey}, t)
		if unplaced {
			pending = append(pending, t.src.SessionKey)
			return false
		}
		return withheld
	}
	ref = strings.TrimSpace(ref)
	var prefixes []string
	if addr, err := format.ParseAddress(ref); err == nil {
		switch addr.Kind {
		case format.AddrPath:
			p := addr.Path
			if strings.HasPrefix(p, "~/") {
				if home, err := os.UserHomeDir(); err == nil {
					p = filepath.Join(home, p[2:])
				}
			}
			a.mu.Lock()
			t := a.targets[filepath.Clean(p)]
			a.mu.Unlock()
			if t != nil && t.kind == kindTranscript && denied(t) {
				if t.src.SessionKey != "" {
					return t.src.SessionKey, nil
				}
				return p, nil
			}
		case format.AddrMessage:
			prefixes = append(prefixes, addr.Session)
		default:
			prefixes = append(prefixes, addr.Token)
		}
	}
	if i := strings.IndexFunc(ref, notSessionIDRune); i >= format.MinPrefix {
		prefixes = append(prefixes, ref[:i])
	}
	names := func(session string) bool {
		if strings.Contains(ref, session) {
			return true
		}
		for _, p := range prefixes {
			if p != "" && strings.HasPrefix(session, p) {
				return true
			}
		}
		return false
	}
	a.mu.Lock()
	var match []*target
	for _, t := range a.targets {
		if t.kind == kindTranscript && t.src.SessionKey != "" && names(t.src.SessionKey) {
			match = append(match, t)
		}
	}
	a.mu.Unlock()
	for _, t := range match {
		if denied(t) {
			return t.src.SessionKey, nil
		}
	}
	for _, d := range a.stores() {
		a.loadStoreModes(ctx, d, pv)
		a.mu.Lock()
		for session, m := range d.modes {
			if names(session) && m != pathpolicy.Allow {
				a.mu.Unlock()
				return session, nil
			}
		}
		a.mu.Unlock()
	}
	if len(pending) > 0 {
		slices.Sort(pending)
		return "", &devicebus.PlacementPending{
			Session: pending[0],
			Epoch:   a.antigravityCatalogSeq(),
			Confirm: func(ctx context.Context) bool {
				// Discovery may retire a target during placement. Keep every local
				// match to this ref subject to a positive policy decision.
				for _, id := range pending {
					withheld, unplaced := a.antigravityReportState(ctx, id)
					if unplaced && a.antigravityTracked(id) && !a.antigravityCatalogCurrent() {
						if a.ensureAntigravityCatalog(ctx) == nil {
							withheld, unplaced = a.antigravityReportState(ctx, id)
						}
					}
					if withheld || unplaced {
						return false
					}
				}
				return true
			},
		}
	}
	return "", nil
}

// notSessionIDRune reports whether r cannot be part of a session id.
func notSessionIDRune(r rune) bool {
	return !(r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z')
}

// BusRepoWithheld reports whether a repo a bus request names may not
// reach the server (devicebus Config.RepoWithheld, issue #71). An
// absolute path is decided as a session placed there would be. A name is
// withheld when the device has sessions on a repo by that name and every
// one is withheld: the name tells the server nothing the device's other
// sessions do not. A session is on a repo by that name as --repo
// expansion matches one (local.ExpandRepo): its checkout's or main
// checkout's directory name, or its origin by name or owner/name, in any
// case. A glob, or a name no session has, names nothing.
func (a *Agent) BusRepoWithheld(ctx context.Context, repo string) (bool, error) {
	pv := a.policy()
	repo = strings.TrimRight(strings.TrimSpace(repo), "/")
	if pv.pol.Empty() || repo == "" || strings.ContainsAny(repo, "*?[") {
		return false, nil
	}
	if filepath.IsAbs(repo) {
		pl := a.resolve(repo, "")
		return a.decideOne(pv.pol, placed{pl: pl, how: cwdHow(pl)}).Mode != pathpolicy.Allow, nil
	}
	rows, err := a.store.DB().QueryContext(ctx, `SELECT agent, session_id, COALESCE(repo_root, cwd, '') FROM conversations
		WHERE depth = 0 AND deleted_in_generation IS NULL AND (COALESCE(repo_root, cwd, '') = ? OR COALESCE(repo_root, cwd, '') LIKE ? ESCAPE '\')`,
		repo, "%/"+strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(repo))
	if err != nil {
		return false, err
	}
	var keys []placeKey
	for rows.Next() {
		var agent, session, root string
		if err := rows.Scan(&agent, &session, &root); err != nil {
			rows.Close()
			return false, err
		}
		if filepath.Base(strings.TrimRight(root, "/")) == repo {
			keys = append(keys, placeKey{transcript.Agent(agent), session})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return false, err
	}
	places, err := a.store.Placements(ctx)
	if err != nil {
		return false, err
	}
	for _, p := range places {
		if repoNamed(p.Placement, repo) {
			keys = append(keys, placeKey{p.Agent, p.SessionID})
		}
	}
	if len(keys) == 0 {
		return false, nil
	}
	paths := a.transcriptsBySession()
	for _, k := range keys {
		if a.reportable(ctx, k, paths[k]) {
			return false, nil
		}
	}
	return true, nil
}

// repoNamed reports whether a placement is on a repo name names, as
// local.ExpandRepo matches a name: without a slash, the directory name of
// its checkout or main checkout or the name of its origin; with one, a
// path suffix of its main checkout or its origin. Any case.
func repoNamed(p pathpolicy.Placement, name string) bool {
	lower := strings.ToLower(name)
	if !strings.Contains(name, "/") {
		for _, n := range []string{localindex.RepoName(p.Worktree, ""), localindex.RepoName(p.Main, ""), localindex.RepoName("", p.Remote)} {
			if n != "" && strings.EqualFold(n, name) {
				return true
			}
		}
		return false
	}
	return p.Remote != "" && (strings.EqualFold(p.Remote, name) || strings.HasSuffix(strings.ToLower(p.Remote), "/"+lower)) ||
		p.Main != "" && strings.HasSuffix(strings.ToLower(p.Main), "/"+lower)
}

// BusRoot is the top-level session a subagent's session belongs to, or
// session itself (issue #107). A subagent is not a session a message can
// be addressed to: peers lists top-level sessions only, and its hooks
// carry the parent's id. So a subagent sends, and reads its inbox, as its
// session, and a reply reaches the session. Claude Code subagents already
// call as their session (the caller rule finds the parent's process);
// a Codex subagent's shell and MCP calls name its own thread
// (CODEX_THREAD_ID, _meta.threadId), which the index links to its parent
// (session_meta.source.subagent). A thread the index does not hold yet is
// indexed first, by session id.
func (a *Agent) BusRoot(ctx context.Context, agent, session string) string {
	if session == "" {
		return ""
	}
	root, found := a.busParent(ctx, agent, session)
	if !found {
		path := ""
		if agent == "" || transcript.Agent(agent) == transcript.AgentCodex {
			// A Codex thread _meta or CODEX_THREAD_ID names may be a
			// rollout no pass has found yet (a subagent just spawned):
			// its file name holds the id (issue #71).
			path = codex.FindRollout(filepath.Join(a.cfg.CodexHome, codex.SessionsDir, "x"), session)
		}
		if _, err := a.FlushPath(ctx, path, session); err == nil {
			root, _ = a.busParent(ctx, agent, session)
		}
	}
	return root
}

// busParent climbs the session's parent links (at most eight) to a
// top-level session. found reports whether the index holds the session.
func (a *Agent) busParent(ctx context.Context, agent, session string) (root string, found bool) {
	root = session
	for i := range 8 {
		var parent string
		var depth int
		err := a.store.DB().QueryRowContext(ctx, `SELECT depth, COALESCE(parent_session_id, '') FROM conversations
			WHERE session_id = ? AND (? = '' OR agent = ?) AND deleted_in_generation IS NULL ORDER BY depth LIMIT 1`, root, agent, agent).Scan(&depth, &parent)
		if err != nil {
			return root, i > 0
		}
		if depth == 0 || parent == "" || parent == root {
			return root, true
		}
		root = parent
	}
	return root, true
}

// transcriptsBySession maps each session to its main transcript.
func (a *Agent) transcriptsBySession() map[placeKey]*target {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := map[placeKey]*target{}
	for _, t := range a.targets {
		if t.kind == kindTranscript && t.root == "" && t.src.SessionKey != "" {
			out[placeKey{t.src.Agent, t.src.SessionKey}] = t
		}
	}
	return out
}

// reportable reports whether the path rules let the session reach the
// server. A session not placed yet is not reported.
func (a *Agent) reportable(ctx context.Context, key placeKey, t *target) bool {
	withheld, _ := a.reportState(ctx, key, t)
	return !withheld
}

// reportState is reportable's answer as the bus takes it: withheld when
// the session may not reach the server, and unplaced when that is only
// because its path rules are not decided yet (a new transcript whose
// first complete line has not named its directory).
func (a *Agent) reportState(ctx context.Context, key placeKey, t *target) (withheld, unplaced bool) {
	if d := a.storeOf(key.agent); d != nil {
		return a.storeMode(ctx, d, key.session) != pathpolicy.Allow, false
	} else if key.agent == transcript.AgentDevin || key.agent == transcript.AgentOpencode {
		return true, false // a store this device does not read
	}
	if key.agent == transcript.AgentAntigravity {
		if t == nil {
			return true, true
		}
		// A refresh changes workspace placements before publishing the new
		// catalog. Do not report against the intermediate state.
		a.agyCatalogMu.RLock()
		defer a.agyCatalogMu.RUnlock()
		if !a.antigravityCatalogCurrent() {
			return true, true
		}
	}
	if t == nil {
		return true, false
	}
	m, known := a.modeOf(t)
	return !known || m != pathpolicy.Allow, !known
}

// busCheckPlacement revalidates Antigravity presence before the bus uses a
// cached entry to authorize a request.
func (a *Agent) busCheckPlacement(ctx context.Context, s devicebus.Session) (withheld, unplaced bool) {
	if transcript.Agent(s.Agent) != transcript.AgentAntigravity {
		return s.Withheld, s.Unplaced
	}
	return a.antigravityReportState(ctx, s.SessionID)
}

func (a *Agent) antigravityReportState(ctx context.Context, id string) (withheld, unplaced bool) {
	a.mu.Lock()
	t := a.targets[antigravityPath(a.cfg.AntigravityRoot, id)]
	a.mu.Unlock()
	return a.reportState(ctx, placeKey{transcript.AgentAntigravity, id}, t)
}

// BusPlace indexes a session now (devicebus Config.Place): a request
// names a session presence does not list placed yet.
func (a *Agent) BusPlace(ctx context.Context, session string) error {
	if root := a.cfg.AntigravityRoot; root != "" {
		if err := a.waitDiscovered(ctx); err != nil {
			return err
		}
		path := antigravityPath(root, session)
		a.mu.Lock()
		t := a.targets[path]
		tracked := t != nil && t.src.Agent == transcript.AgentAntigravity && t.src.SessionKey == session
		a.mu.Unlock()
		if tracked {
			if err := a.ensureAntigravityCatalog(ctx); err != nil {
				return err
			}
			a.mu.Lock()
			indexed := t.indexedWith != ""
			a.mu.Unlock()
			if indexed && a.antigravityPlacementReady(session) {
				// The bus can use an existing index row as soon as its
				// workspace policy is current.
				return nil
			}
		} else if _, ok := antigravitySource(root, session); !ok {
			path = ""
		}
		// With a canonical path, FlushPath can discover a new transcript
		// and reconcile its workspace before indexing it.
		_, err := a.FlushPath(ctx, path, session)
		return err
	}
	_, err := a.FlushPath(ctx, "", session)
	return err
}
