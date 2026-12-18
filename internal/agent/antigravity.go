package agent

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/flopwire/flopwire/internal/devicesync"
	"github.com/flopwire/flopwire/internal/fsprobe"
	"github.com/flopwire/flopwire/internal/pathpolicy"
	"github.com/flopwire/flopwire/internal/syncproto"
	"github.com/flopwire/flopwire/internal/transcript"
	"github.com/flopwire/flopwire/internal/transcript/antigravity"
)

var errAntigravityCatalogPending = errors.New("agent: Antigravity workspace catalog reconciliation pending")

func antigravityPath(root, id string) string {
	return filepath.Join(root, id, ".system_generated", "logs", "transcript.jsonl")
}

func antigravitySource(root, id string) (transcript.Source, bool) {
	dir := filepath.Join(root, id)
	path := antigravityPath(root, id)
	if id == "" || antigravity.SessionID(path) != id {
		return transcript.Source{}, false
	}
	// The CLI creates ordinary nested directories. A linked artifact or
	// session directory can lead outside the transcript store.
	for _, d := range []string{dir, filepath.Join(dir, ".system_generated"), filepath.Dir(path)} {
		if fi, err := fsprobe.Lstat(d); err != nil || !fi.IsDir() {
			return transcript.Source{}, false
		}
	}
	if fi, err := fsprobe.Lstat(path); err != nil || !fi.Mode().IsRegular() {
		return transcript.Source{}, false
	}
	return transcript.Source{
		Agent: transcript.AgentAntigravity, Path: path, SessionKey: id,
		StorageKind: transcript.StorageJSONLAppend, Parser: antigravity.ParserName,
	}, true
}

func (a *Agent) discoverAntigravity() ([]transcript.Source, error) {
	root := a.cfg.AntigravityRoot
	if root == "" {
		return nil, nil
	}
	entries, err := fsprobe.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var sources []transcript.Source
	for _, entry := range entries {
		if entry.IsDir() {
			if src, ok := antigravitySource(root, entry.Name()); ok {
				sources = append(sources, src)
			}
		}
	}
	return sources, nil
}

// watchAntigravity watches each level of recently changed conversation
// directories so a new transcript can arrive after its parent is discovered.
func (a *Agent) watchAntigravity(now time.Time, add func(string)) {
	root := a.cfg.AntigravityRoot
	if root == "" {
		return
	}
	entries, _ := fsprobe.ReadDir(root)
	type conversationDir struct {
		path string
		mod  time.Time
	}
	var recent []conversationDir
	for _, entry := range entries {
		if !entry.IsDir() || antigravity.SessionID(antigravityPath(root, entry.Name())) == "" {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		fsprobe.Note(fsprobe.OpStat, dir)
		if fi, err := entry.Info(); err == nil && now.Sub(fi.ModTime()) < recentProject {
			recent = append(recent, conversationDir{dir, fi.ModTime()})
		}
	}
	sort.SliceStable(recent, func(i, j int) bool { return recent[i].mod.After(recent[j].mod) })
	for _, entry := range recent {
		generated := filepath.Join(entry.path, ".system_generated")
		for _, dir := range []string{entry.path, generated, filepath.Join(generated, "logs")} {
			if fi, err := fsprobe.Lstat(dir); err != nil || !fi.IsDir() {
				break
			}
			add(dir)
		}
	}
}

const antigravityCatalogReadAttempts = 4

type antigravityCatalog struct {
	stamp [3]transcript.Identity
	ready bool
	seq   uint64
	rows  map[string]antigravity.Metadata
}

func (a *Agent) antigravityCatalogPath() string {
	return filepath.Join(filepath.Dir(a.cfg.AntigravityRoot), "conversation_summaries.db")
}

func (a *Agent) antigravityCatalogStamp() ([3]transcript.Identity, error) {
	catalog := a.antigravityCatalogPath()
	var stamp [3]transcript.Identity
	for i, path := range []string{catalog, catalog + "-wal", filepath.Join(filepath.Dir(catalog), "cache", "conversation_metadata.json")} {
		id, err := transcript.StatIdentity(path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return stamp, err
		}
		stamp[i] = id
	}
	return stamp, nil
}

func (a *Agent) antigravityCatalogCurrent() bool {
	if a.cfg.AntigravityRoot == "" {
		return false
	}
	stamp, err := a.antigravityCatalogStamp()
	a.mu.Lock()
	defer a.mu.Unlock()
	return err == nil && a.agyCatalog.ready && stamp == a.agyCatalog.stamp
}

func (a *Agent) antigravityCatalogSeq() uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.agyCatalog.seq
}

func (a *Agent) antigravityTracked(id string) bool {
	if a.cfg.AntigravityRoot == "" || id == "" {
		return false
	}
	path := antigravityPath(a.cfg.AntigravityRoot, id)
	a.mu.Lock()
	t := a.targets[path]
	a.mu.Unlock()
	return t != nil
}

// A queued upload or send can reconcile a vendor write before the next sweep.
func (a *Agent) ensureAntigravityCatalog(ctx context.Context) error {
	if a.antigravityCatalogCurrent() {
		return nil
	}
	settled := a.refreshAntigravityMetadataScope(ctx, &found{}, false)
	if err := ctx.Err(); err != nil {
		return err
	}
	if !settled || !a.antigravityCatalogCurrent() {
		return errAntigravityCatalogPending
	}
	return nil
}

func (a *Agent) antigravityMetadata(_ context.Context, id string) (antigravity.Metadata, error) {
	a.mu.Lock()
	catalog := a.agyCatalog
	a.mu.Unlock()
	metadata := catalog.rows[id]
	if catalog.lineage(id) == nil {
		metadata.ParentSessionID, metadata.Depth = "", 0
	}
	return metadata, nil
}

func (a *Agent) antigravityPlacementReady(id string) bool {
	a.mu.Lock()
	catalog := a.agyCatalog
	a.mu.Unlock()
	dirs, ready := catalog.workspaces(id)
	if ready && len(dirs) == 0 {
		// A session that never had a placement uses the unplaceable
		// policy. A prior placement needs fresh workspace evidence.
		p, _ := a.storedPlace(placeKey{transcript.AgentAntigravity, id})
		return p.pl.Cwd == ""
	}
	return ready
}

// workspaces attributes both the current conversation's workspace and
// the workspaces of every parent. A root without any workspace uses the
// ordinary unplaceable policy.
func (c antigravityCatalog) workspaces(id string) ([]string, bool) {
	if !c.ready {
		return nil, false
	}
	row := c.rows[id]
	if row.Invalid || row.ParentSessionID == "" && row.Depth > 0 {
		return nil, false
	}
	if row.ParentSessionID == "" {
		if row.Cwd == "" {
			return nil, true
		}
		return append([]string{row.Cwd}, row.OtherCwds...), true
	}

	var dirs []string
	seen := make(map[string]bool)
	for id != "" {
		if seen[id] {
			return nil, false
		}
		row, ok := c.rows[id]
		if row.Invalid || (!ok && len(seen) > 0) || (row.ParentSessionID == "" && row.Depth > 0) {
			return nil, false
		}
		if row.Cwd != "" {
			dirs = append(dirs, row.Cwd)
			dirs = append(dirs, row.OtherCwds...)
		}
		seen[id] = true
		id = row.ParentSessionID
	}
	return dirs, len(dirs) > 0
}

// lineage returns an authorized candidate only when every link agrees with
// the catalog's recorded depths. An explicitly known root can clear older
// child metadata, whereas a missing or malformed entry supplies no facts.
func (c antigravityCatalog) lineage(id string) *syncproto.AntigravityLineage {
	if _, ready := c.workspaces(id); !ready {
		return nil
	}
	first, exists := c.rows[id]
	if !exists || !first.LineageKnown {
		return nil
	}
	for depth := first.Depth; ; depth-- {
		row, exists := c.rows[id]
		if id == "" || antigravity.SessionID(antigravityPath("", id)) != id ||
			!exists || !row.LineageKnown || row.Invalid || row.Depth != depth || (row.ParentSessionID == "") != (depth == 0) || strings.EqualFold(row.ParentSessionID, id) {
			return nil
		}
		if depth == 0 {
			return &syncproto.AntigravityLineage{ParentSessionID: first.ParentSessionID, Depth: first.Depth}
		}
		id = row.ParentSessionID
	}
}

func (a *Agent) antigravityLineage(id string) *syncproto.AntigravityLineage {
	a.mu.Lock()
	catalog := a.agyCatalog
	a.mu.Unlock()
	lineage := catalog.lineage(id)
	if lineage == nil {
		return nil
	}
	// The child's placement includes current ancestor workspaces. An
	// ancestor may also have a more restrictive recorded placement from a
	// workspace it used before the child appeared.
	pv := a.policy()
	for parent := lineage.ParentSessionID; parent != ""; parent = catalog.rows[parent].ParentSessionID {
		if pl, found := a.storedPlace(placeKey{transcript.AgentAntigravity, parent}); found &&
			(!settled(pv.pol, pl) || a.decide(pv.pol, pl).Mode != pathpolicy.Allow) {
			return nil
		}
	}
	return lineage
}

// refreshAntigravityMetadata reconciles catalog edits independently of
// transcript watermarks, before the ordinary gates can index or offer a file.
func (a *Agent) refreshAntigravityMetadata(ctx context.Context, f *found) {
	a.refreshAntigravityMetadataScope(ctx, f, false)
}

func (a *Agent) refreshAntigravityMetadataScope(ctx context.Context, f *found, scopeHeld bool) bool {
	if a.cfg.AntigravityRoot == "" {
		return false
	}
	a.agyCatalogMu.Lock()
	if ctx.Err() != nil {
		a.agyCatalogMu.Unlock()
		return false
	}
	settled, needWithhold := a.refreshAntigravityMetadataLocked(ctx, f)
	a.agyCatalogMu.Unlock()
	if needWithhold {
		a.kickWithholdsScope(ctx, scopeHeld)
	}
	return settled
}

func (a *Agent) refreshAntigravityMetadataLocked(ctx context.Context, f *found) (settled, needWithhold bool) {
	a.mu.Lock()
	old := a.agyCatalog
	a.mu.Unlock()
	current := old
	stamp, err := a.antigravityCatalogStamp()
	if err == nil && old.ready && stamp == old.stamp {
		settled = true
	} else {
		var (
			lastStamp    [3]transcript.Identity
			lastRows     map[string]antigravity.Metadata
			haveSnapshot bool
			cacheStable  bool
		)
		for range antigravityCatalogReadAttempts {
			if ctx.Err() != nil {
				return false, false
			}
			before, readErr := a.antigravityCatalogStamp()
			if readErr != nil {
				err = readErr
				break
			}
			rows, readErr := antigravity.ReadAllMetadata(ctx, a.antigravityCatalogPath())
			if readErr != nil {
				err = readErr
				break
			}
			after, readErr := a.antigravityCatalogStamp()
			if readErr != nil {
				err = readErr
				break
			}
			lastStamp, lastRows, haveSnapshot, cacheStable, err = before, rows, true, before[2] == after[2], nil
			if before == after {
				settled = true
				break
			}
		}
		if ctx.Err() != nil {
			return false, false
		}
		switch {
		case err != nil:
			current = antigravityCatalog{stamp: lastStamp, seq: old.seq}
			a.log.Warn("agent: reading Antigravity workspace catalog", "err", err)
		case haveSnapshot:
			// Keep ready=true when the JSON fallback cache was unchanged (SQLite SELECT is
			// snapshot-consistent) so existing placements are retained; stamp stays stale so bus/upload fail closed.
			current = antigravityCatalog{stamp: lastStamp, ready: settled || cacheStable, seq: old.seq + 1, rows: lastRows}
		}
	}
	changed := old.ready != current.ready || old.stamp != current.stamp || old.seq != current.seq
	type pendingTarget struct {
		path     string
		t        *target
		isNew    bool
		sourceID int64
	}
	a.mu.Lock()
	seen := make(map[string]bool)
	var pending []pendingTarget
	if changed {
		for path, t := range a.targets {
			if t.src.Agent == transcript.AgentAntigravity {
				seen[path] = true
				pending = append(pending, pendingTarget{path: path, t: t, isNew: false, sourceID: t.sourceID})
			}
		}
	}
	for _, t := range f.targets {
		if t.src.Agent == transcript.AgentAntigravity && a.targets[t.path] == nil && !seen[t.path] {
			seen[t.path] = true
			pending = append(pending, pendingTarget{path: t.path, t: t, isNew: true, sourceID: t.sourceID})
		}
	}
	a.mu.Unlock()
	for _, p := range pending {
		path, t := p.path, p.t
		dirs, ready := current.workspaces(t.src.SessionKey)
		previous, wasReady := old.workspaces(t.src.SessionKey)
		lineage := current.lineage(t.src.SessionKey)
		lineageChanged := !sameAntigravityLineage(lineage, old.lineage(t.src.SessionKey))
		if !p.isNew && !lineageChanged && ready == wasReady && slices.Equal(dirs, previous) {
			continue
		}
		if ready {
			tt, recErr := a.recordCwds(ctx, t, dirs)
			if recErr == nil {
				var w bool
				_, w, recErr = a.tightenScope(ctx, t, p.sourceID, tt, false)
				needWithhold = needWithhold || w
			}
			if recErr == nil && p.sourceID != 0 && lineageChanged && lineage != nil {
				recErr = a.store.UpdateAntigravityLineage(ctx, p.sourceID, t.src.SessionKey, lineage.ParentSessionID, lineage.Depth)
			}
			if recErr != nil {
				current.ready = false
				settled = false
				a.log.Warn("agent: reconciling Antigravity workspace policy", "err", recErr)
			}
		}
		a.mu.Lock()
		delete(a.notified, path)
		t.modeGen = 0
		if ready && !wasReady && t.indexedWith == "" {
			t.seen = transcript.Identity{} // recheck a transcript previously held
		}
		a.mu.Unlock()
	}
	a.mu.Lock()
	a.agyCatalog = current
	a.mu.Unlock()
	return settled, needWithhold
}

func sameAntigravityLineage(a, b *syncproto.AntigravityLineage) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// authorizeAntigravityCapture holds captureScopeMu.RLock() to order policy switches
// against in-flight uploads, while verifyAntigravityCapture rechecks Antigravity
// catalog policy and lineage under agyCatalogMu before each handover. Concurrent
// catalog denials between a passing Check and server persistence are rejected by
// server withhold tombstones.
func (a *Agent) authorizeAntigravityCapture(ctx context.Context, spec devicesync.SourceSpec) (*devicesync.CaptureAuthorization, error) {
	a.captureScopeMu.RLock()
	if err := a.verifyAntigravityCapture(ctx, spec); err != nil {
		a.captureScopeMu.RUnlock()
		return nil, err
	}
	check := func(ctx context.Context) error {
		return a.verifyAntigravityCapture(ctx, spec)
	}
	return &devicesync.CaptureAuthorization{LeaseOnly: true, Check: check, Release: a.captureScopeMu.RUnlock}, nil
}

// verifyAntigravityCapture checks capture authorization while the caller holds
// captureScopeMu.RLock(). On a stale catalog it refreshes under agyCatalogMu
// and verifies policy and lineage atomically before releasing agyCatalogMu.
func (a *Agent) verifyAntigravityCapture(ctx context.Context, spec devicesync.SourceSpec) error {
	a.agyCatalogMu.RLock()
	if a.antigravityCatalogCurrent() {
		ok := a.allowUpload(spec) &&
			(spec.AntigravityLineage == nil || sameAntigravityLineage(spec.AntigravityLineage, a.antigravityLineage(spec.SessionKey)))
		a.agyCatalogMu.RUnlock()
		if !ok {
			return errAntigravityCatalogPending
		}
		return nil
	}
	a.agyCatalogMu.RUnlock()

	a.agyCatalogMu.Lock()
	if ctx.Err() != nil {
		a.agyCatalogMu.Unlock()
		return ctx.Err()
	}
	settled, needWithhold := a.refreshAntigravityMetadataLocked(ctx, &found{})
	ok := ctx.Err() == nil && settled && a.allowUpload(spec) &&
		(spec.AntigravityLineage == nil || sameAntigravityLineage(spec.AntigravityLineage, a.antigravityLineage(spec.SessionKey)))
	a.agyCatalogMu.Unlock()
	if needWithhold {
		a.kickWithholdsScope(ctx, true)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !ok {
		return errAntigravityCatalogPending
	}
	return nil
}
