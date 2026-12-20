package agent

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/flopwire/flopwire/internal/localindex"
	"github.com/flopwire/flopwire/internal/pathpolicy"
	"github.com/flopwire/flopwire/internal/transcript"
	"github.com/flopwire/flopwire/internal/transcript/claude"
	"github.com/flopwire/flopwire/internal/transcript/cowork"
	"github.com/flopwire/flopwire/internal/transcript/desktopcode"
)

// refreshCowork runs before files reach the worker pool. Host locations are
// stored monotonically in placements: revoking an app grant must not remove
// the rules protecting work already performed in that folder. The origin is
// durable, so pending uploads and CLI overlaps remain held after a restart or
// disappearance of app metadata.
func (a *Agent) refreshCowork(ctx context.Context) {
	waitDone := a.work.refreshLockWait.Begin()
	a.coworkMu.Lock()
	defer a.coworkMu.Unlock()
	if a.coworkInitialized && a.refreshCoworkUnchanged(ctx) {
		waitDone.End()
		defer a.work.refresh.Begin().End()
		return
	}
	a.captureScopeMu.Lock()
	defer a.captureScopeMu.Unlock()
	waitDone.End()
	defer a.work.refresh.Begin().End()
	a.refreshDesktopCodeLocked(ctx)
	a.refreshCoworkLocked(ctx)
	a.coworkInitialized = true
}

// refreshCoworkUnchanged performs read-only discovery while holding only
// coworkMu. When desktop metadata, historical facts, child scope, and stored
// placements match the published snapshot, callers skip captureScopeMu.Lock().
// Any error, pending state, or difference returns false so refreshCowork takes
// the exclusive gate and re-discovers fresh.
func (a *Agent) refreshCoworkUnchanged(ctx context.Context) bool {
	a.mu.Lock()
	hasPending := a.coworkError != "" || a.desktopCodeError != "" || a.coworkHistoryReadErr != nil ||
		len(a.coworkPendingUnknown) > 0 || len(a.coworkHistoryFailures) > 0
	prevDC := a.desktopCodeResult
	prevCowork := a.coworkResult
	prevFamilies := a.coworkFamilies
	a.mu.Unlock()
	if hasPending {
		return false
	}
	dc, dcErr := desktopcode.Discover(a.cfg.DesktopCodeRoot, a.cfg.ClaudeProjects)
	if dcErr != nil || !desktopCodeResultEqual(dc, prevDC) {
		return false
	}
	facts, historyErr := a.store.CoworkHistoricalUnknownFacts(ctx)
	if historyErr != nil {
		return false
	}
	r, rErr := cowork.Discover(a.cfg.CoworkRoot)
	if rErr != nil || !coworkResultEqual(r, prevCowork) {
		return false
	}
	scopes := append([]cowork.Link(nil), r.IdentityLinks...)
	codeScopes, codeRoots := a.desktopCodeCoworkScopes(r)
	scopes = append(scopes, codeScopes...)
	historicalFacts := make(map[string]bool, len(facts))
	for _, session := range facts {
		historicalFacts[session] = true
		old, ok := a.storedPlace(placeKey{transcript.AgentClaude, session})
		if !ok || old.how != localindex.PlacedByCoworkUnknown {
			return false
		}
		scopes = append(scopes, cowork.Link{NativeSessionID: session, CLISessionID: session})
	}
	a.mu.Lock()
	for key, p := range a.places {
		if key.agent == transcript.AgentClaude && p.how == localindex.PlacedByCoworkUnknown && !historicalFacts[key.session] {
			historicalFacts[key.session] = true
			scopes = append(scopes, cowork.Link{NativeSessionID: key.session, CLISessionID: key.session})
		}
	}
	a.mu.Unlock()
	groups := map[string]map[string]bool{}
	addMember := func(root, session string) {
		if groups[root] == nil {
			groups[root] = map[string]bool{}
		}
		groups[root][session] = true
	}
	for _, link := range r.IdentityLinks {
		addMember(link.NativeSessionID, link.NativeSessionID)
	}
	for _, link := range codeScopes {
		addMember(link.NativeSessionID, link.NativeSessionID)
	}
	a.desktopCodeCoworkFamilies(groups)
	for session := range historicalFacts {
		addMember(session, session)
	}
	for _, entry := range r.Sessions {
		s, link := entry.Session, entry.Link
		scopes = append(scopes, link)
		addMember(s.SessionID, s.SessionID)
		for _, sa := range s.Subagents {
			child := link
			child.NativeSessionID = "agent-" + sa.AgentID
			scopes = append(scopes, child)
			addMember(s.SessionID, child.NativeSessionID)
		}
	}
	capturedChildren := map[string]bool{}
	parents := map[string]cowork.Link{}
	for _, link := range scopes {
		if link.NativeSessionID == link.CLISessionID {
			parents[link.NativeSessionID] = link
		}
	}
	if len(parents) > 0 {
		parentIDs := make([]string, 0, len(parents))
		for parent := range parents {
			parentIDs = append(parentIDs, parent)
		}
		cliSessions, cliErr := claude.DiscoverChildrenForParents(a.cfg.ClaudeProjects, parentIDs)
		if cliErr != nil {
			return false
		}
		for _, session := range cliSessions {
			link := parents[session.SessionID]
			for _, sa := range session.Subagents {
				child := link
				child.NativeSessionID = claude.SubagentSessionID(sa.AgentID)
				scopes = append(scopes, child)
				addMember(session.SessionID, child.NativeSessionID)
			}
		}
	}
	parentRoots := make(map[string][]string, len(parents))
	for root, link := range parents {
		parentRoots[root] = append([]string{a.cfg.ClaudeProjects, link.ProjectsRoot}, codeRoots[root]...)
	}
	childrenDone := a.work.capturedChildren.Begin()
	childrenByParent, err := a.store.CapturedClaudeChildrenForParents(ctx, parentRoots)
	childrenDone.End()
	if err != nil {
		return false
	}
	for root, link := range parents {
		for _, childID := range childrenByParent[root] {
			addMember(root, childID)
			child := link
			child.NativeSessionID = childID
			scopes = append(scopes, child)
			capturedChildren[childID] = true
		}
	}
	if !coworkFamiliesEqual(groups, prevFamilies) {
		return false
	}
	checked := map[string]bool{}
	for _, members := range groups {
		for session := range members {
			if checked[session] {
				continue
			}
			checked[session] = true
			old, ok := a.storedPlace(placeKey{transcript.AgentClaude, session})
			if !ok || !localindex.IsCoworkPlacement(old.how) {
				return false
			}
			if (historicalFacts[session] || capturedChildren[session]) && old.how != localindex.PlacedByCoworkUnknown {
				return false
			}
		}
	}
	for _, link := range scopes {
		key := placeKey{transcript.AgentClaude, link.NativeSessionID}
		p, existed := a.storedPlace(key)
		if !existed || !localindex.IsCoworkPlacement(p.how) {
			return false
		}
		if (historicalFacts[link.NativeSessionID] || capturedChildren[link.NativeSessionID]) && p.how != localindex.PlacedByCoworkUnknown {
			return false
		}
		paths := coworkHostPaths(link)
		if len(paths) > 0 {
			have := map[string]bool{p.pl.Cwd: true}
			for _, q := range decodeOthers(p.others) {
				have[q.Cwd] = true
			}
			for _, path := range paths {
				if !have[path] {
					return false
				}
			}
		}
	}
	return true
}

func coworkResultEqual(a, b cowork.Result) bool {
	if a.MetadataOnly != b.MetadataOnly || a.Unavailable != b.Unavailable || a.Excluded != b.Excluded {
		return false
	}
	if !slices.Equal(a.WatchDirs, b.WatchDirs) || len(a.IdentityLinks) != len(b.IdentityLinks) || len(a.Sessions) != len(b.Sessions) {
		return false
	}
	for i := range a.IdentityLinks {
		if !coworkLinkEqual(a.IdentityLinks[i], b.IdentityLinks[i]) {
			return false
		}
	}
	for i := range a.Sessions {
		if !coworkLinkEqual(a.Sessions[i].Link, b.Sessions[i].Link) || !claudeSessionEqual(a.Sessions[i].Session, b.Sessions[i].Session) {
			return false
		}
	}
	return true
}

func coworkLinkEqual(a, b cowork.Link) bool {
	return a.NativeSessionID == b.NativeSessionID &&
		a.ProjectDir == b.ProjectDir &&
		a.SessionID == b.SessionID &&
		a.CLISessionID == b.CLISessionID &&
		a.MetadataPath == b.MetadataPath &&
		a.ProjectsRoot == b.ProjectsRoot &&
		a.Mapping.Known() == b.Mapping.Known() &&
		a.Mapping.Reason() == b.Mapping.Reason() &&
		slices.Equal(a.Mapping.HostPaths(), b.Mapping.HostPaths())
}

func desktopCodeResultEqual(a, b desktopcode.Result) bool {
	if a.NormalRootState != b.NormalRootState ||
		a.MetadataOnly != b.MetadataOnly ||
		a.Unavailable != b.Unavailable ||
		a.OutOfScope != b.OutOfScope ||
		a.UnreadableMetadata != b.UnreadableMetadata ||
		a.Excluded != b.Excluded {
		return false
	}
	if !slices.Equal(a.WatchDirs, b.WatchDirs) ||
		len(a.CoworkOriginAliases) != len(b.CoworkOriginAliases) ||
		len(a.IdentityLinks) != len(b.IdentityLinks) ||
		len(a.Sessions) != len(b.Sessions) {
		return false
	}
	for i := range a.CoworkOriginAliases {
		x, y := a.CoworkOriginAliases[i], b.CoworkOriginAliases[i]
		if x.SessionID != y.SessionID ||
			x.MetadataPath != y.MetadataPath ||
			x.ImportedFrom != y.ImportedFrom ||
			x.NormalTranscripts != y.NormalTranscripts ||
			!slices.Equal(x.CLISessionIDs, y.CLISessionIDs) {
			return false
		}
	}
	for i := range a.IdentityLinks {
		if !desktopCodeLinkEqual(a.IdentityLinks[i], b.IdentityLinks[i]) {
			return false
		}
	}
	for i := range a.Sessions {
		if !desktopCodeLinkEqual(a.Sessions[i].Link, b.Sessions[i].Link) || !claudeSessionEqual(a.Sessions[i].Session, b.Sessions[i].Session) {
			return false
		}
	}
	return true
}

func desktopCodeLinkEqual(a, b desktopcode.Link) bool {
	return a.SessionID == b.SessionID &&
		a.MetadataPath == b.MetadataPath &&
		a.ProjectsRoot == b.ProjectsRoot &&
		a.NormalTranscripts == b.NormalTranscripts &&
		a.ScopedTranscripts == b.ScopedTranscripts &&
		slices.Equal(a.CLISessionIDs, b.CLISessionIDs)
}

func claudeSessionEqual(a, b *claude.Session) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.SessionID == b.SessionID &&
		a.ProjectDir == b.ProjectDir &&
		a.Transcript == b.Transcript &&
		slices.Equal(a.Subagents, b.Subagents) &&
		slices.Equal(a.Companions, b.Companions)
}

func coworkFamiliesEqual(a, b map[string]map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for root, ma := range a {
		mb, ok := b[root]
		if !ok || len(ma) != len(mb) {
			return false
		}
		for s := range ma {
			if !mb[s] {
				return false
			}
		}
	}
	return true
}

func (a *Agent) refreshCoworkLocked(ctx context.Context) {
	facts, historyErr := a.store.CoworkHistoricalUnknownFacts(ctx)
	a.placeWriteMu.Lock()
	a.mu.Lock()
	a.coworkHistoryReadErr = historyErr
	if historyErr == nil {
		for _, session := range facts {
			key := placeKey{transcript.AgentClaude, session}
			p := a.places[key]
			p.how = localindex.PlacedByCoworkUnknown
			a.places[key] = p
		}
	}
	a.mu.Unlock()
	a.placeWriteMu.Unlock()
	if historyErr != nil {
		a.mu.Lock()
		a.coworkError = "Cowork historical provenance unavailable; Claude sharing held"
		a.mu.Unlock()
		return
	}
	r, err := cowork.Discover(a.cfg.CoworkRoot)
	if err != nil {
		a.mu.Lock()
		a.coworkError = "Cowork container discovery failed"
		a.mu.Unlock()
		a.log.Warn("agent: Cowork discovery failed", "error", err)
		return
	}
	changed := false
	registrationFailed := false
	scopes := append([]cowork.Link(nil), r.IdentityLinks...)
	codeScopes, codeRoots := a.desktopCodeCoworkScopes(r)
	scopes = append(scopes, codeScopes...)
	historicalFacts := map[string]bool{}
	for _, session := range facts {
		historicalFacts[session] = true
	}
	a.mu.Lock()
	for key, p := range a.places {
		if key.agent == transcript.AgentClaude && p.how == localindex.PlacedByCoworkUnknown {
			historicalFacts[key.session] = true
		}
	}
	for key := range a.coworkPendingUnknown {
		historicalFacts[key.session] = true
	}
	a.mu.Unlock()
	for session := range historicalFacts {
		scopes = append(scopes, cowork.Link{NativeSessionID: session, CLISessionID: session})
	}
	groups := map[string]map[string]bool{}
	addMember := func(root, session string) {
		if groups[root] == nil {
			groups[root] = map[string]bool{}
		}
		groups[root][session] = true
	}
	for _, link := range r.IdentityLinks {
		addMember(link.NativeSessionID, link.NativeSessionID)
	}
	for _, link := range codeScopes {
		addMember(link.NativeSessionID, link.NativeSessionID)
	}
	a.desktopCodeCoworkFamilies(groups)
	for session := range historicalFacts {
		addMember(session, session)
	}
	for _, entry := range r.Sessions {
		s, link := entry.Session, entry.Link
		scopes = append(scopes, link)
		addMember(s.SessionID, s.SessionID)
		for _, sa := range s.Subagents {
			child := link
			child.NativeSessionID = "agent-" + sa.AgentID
			scopes = append(scopes, child)
			addMember(s.SessionID, child.NativeSessionID)
		}
	}
	// App metadata may be the only surviving parent evidence. Native captures
	// under the same UUID's configured CLI subtree still establish child scope,
	// even if the main stub and every child file have since been deleted.
	capturedChildren := map[string]bool{}
	parents := map[string]cowork.Link{}
	for _, link := range scopes {
		if link.NativeSessionID == link.CLISessionID {
			parents[link.NativeSessionID] = link
		}
	}
	// Ordinary CLI sweeps already discover this tree; inspect it here only
	// when a verified Cowork parent can establish additional child scope.
	if len(parents) > 0 {
		parentIDs := make([]string, 0, len(parents))
		for parent := range parents {
			parentIDs = append(parentIDs, parent)
		}
		cliSessions, cliErr := claude.DiscoverChildrenForParents(a.cfg.ClaudeProjects, parentIDs)
		if cliErr != nil {
			registrationFailed = true
			a.log.Warn("agent: Cowork CLI child discovery failed", "error", cliErr)
		}
		for _, session := range cliSessions {
			link := parents[session.SessionID]
			for _, sa := range session.Subagents {
				child := link
				child.NativeSessionID = claude.SubagentSessionID(sa.AgentID)
				scopes = append(scopes, child)
				addMember(session.SessionID, child.NativeSessionID)
			}
		}
	}
	// Scan captured metadata once for the verified parents. Every parent keeps
	// its own configured roots; a shared child identity alone supplies no link.
	parentRoots := make(map[string][]string, len(parents))
	for root, link := range parents {
		parentRoots[root] = append([]string{a.cfg.ClaudeProjects, link.ProjectsRoot}, codeRoots[root]...)
	}
	childrenDone := a.work.capturedChildren.Begin()
	childrenByParent, err := a.store.CapturedClaudeChildrenForParents(ctx, parentRoots)
	childrenDone.End()
	if err != nil {
		registrationFailed = true
		a.log.Warn("agent: Cowork historical child scope failed", "error", err)
	}
	for root, link := range parents {
		children := childrenByParent[root]
		for _, childID := range children {
			addMember(root, childID)
			child := link
			child.NativeSessionID = childID
			scopes = append(scopes, child)
			capturedChildren[childID] = true
		}
	}
	// Classify the whole verified parent/child group before writing any member.
	// An orphan child's prior capture also predates proof of its parent's scope.
	// Current metadata-only unknown mappings do not constitute historical bytes.
	historical := map[string]bool{}
	checked := map[string]bool{}
	for _, members := range groups {
		for session := range members {
			if checked[session] {
				continue
			}
			checked[session] = true
			old, _ := a.storedPlace(placeKey{transcript.AgentClaude, session})
			a.mu.Lock()
			pending := a.coworkPendingUnknown[placeKey{transcript.AgentClaude, session}]
			a.mu.Unlock()
			historical[session] = historicalFacts[session] || old.how == localindex.PlacedByCoworkUnknown || pending
			if !localindex.IsCoworkPlacement(old.how) {
				have, err := a.store.SessionHasEvidence(ctx, transcript.AgentClaude, session)
				if err != nil {
					registrationFailed = true
					a.log.Warn("agent: Cowork legacy evidence unavailable", "error", err)
				}
				historical[session] = historical[session] || have || capturedChildren[session]
			}
		}
	}
	groupUnknown := map[string]bool{}
	for changed := true; changed; {
		changed = false
		for _, members := range groups {
			unknown := false
			for session := range members {
				unknown = unknown || historical[session] || groupUnknown[session]
			}
			if unknown {
				for session := range members {
					if !groupUnknown[session] {
						groupUnknown[session] = true
						changed = true
					}
				}
			}
		}
	}
	var familyFacts []string
	for session := range groupUnknown {
		familyFacts = append(familyFacts, session)
	}
	historyErr = a.store.MarkCoworkHistoricalUnknown(ctx, familyFacts)
	a.mu.Lock()
	if a.coworkHistoryFailures == nil {
		a.coworkHistoryFailures = map[placeKey]error{}
	}
	for _, session := range familyFacts {
		key := placeKey{transcript.AgentClaude, session}
		if historyErr != nil {
			a.coworkHistoryFailures[key] = historyErr
		} else {
			delete(a.coworkHistoryFailures, key)
		}
	}
	a.coworkFamilies = groups
	a.mu.Unlock()
	if historyErr != nil {
		a.mu.Lock()
		a.coworkResult = r
		a.coworkError = "Cowork historical provenance commit failed; evidence held"
		if a.coworkPendingUnknown == nil {
			a.coworkPendingUnknown = map[placeKey]bool{}
		}
		for session := range groupUnknown {
			a.coworkPendingUnknown[placeKey{transcript.AgentClaude, session}] = true
		}
		a.mu.Unlock()
		a.log.Warn("agent: Cowork historical fact commit failed", "error", historyErr)
		return // Last proof stays intact until the whole family fact commits.
	}
	for _, link := range scopes {
		for _, session := range []string{link.NativeSessionID} {
			key := placeKey{transcript.AgentClaude, session}
			p, existed := a.storedPlace(key)
			old := p
			paths := coworkHostPaths(link)
			have := map[string]bool{p.pl.Cwd: true}
			for _, q := range decodeOthers(p.others) {
				have[q.Cwd] = true
			}
			var add []pathpolicy.Placement
			for _, path := range paths {
				if !have[path] {
					add = append(add, a.resolve(path, ""))
					have[path] = true
				}
			}
			if !existed && len(add) > 0 {
				p.pl = add[0]
				add = add[1:]
			}
			p.others = mergeOthers(p.others, encodeOthers(add))
			p.how = localindex.PlacedByCowork
			if groupUnknown[session] || old.how == localindex.PlacedByCoworkUnknown {
				p.how = localindex.PlacedByCoworkUnknown
			}
			// These locations come from host metadata, not a deleted VM checkout.
			p.checked = time.Now().UnixMilli()
			if existed {
				p.checked = old.checked
				if p.checked == 0 {
					p.checked = time.Now().UnixMilli()
				}
			}
			if !existed || p != old {
				if err := a.saveCoworkPlace(ctx, key, p); err != nil {
					registrationFailed = true
					a.log.Warn("agent: Cowork policy registration failed", "error", err)
				} else {
					changed = true
				}
			}
		}
	}
	a.mu.Lock()
	a.coworkResult = r
	pendingUnknown := map[placeKey]bool{}
	for key := range a.coworkPendingUnknown {
		if p, ok := a.places[key]; !ok || p.how != localindex.PlacedByCoworkUnknown {
			pendingUnknown[key] = true
		}
	}
	for session := range groupUnknown {
		key := placeKey{transcript.AgentClaude, session}
		if p, ok := a.places[key]; !ok || p.how != localindex.PlacedByCoworkUnknown {
			pendingUnknown[key] = true
		}
	}
	a.coworkPendingUnknown = pendingUnknown
	a.coworkError = ""
	if registrationFailed {
		a.coworkError = "Cowork policy registration failed; evidence held"
	}
	a.mu.Unlock()
	if changed || registrationFailed {
		a.polMu.Lock()
		a.enforce(ctx, a.policy().pol)
		a.polMu.Unlock()
	}
}

// saveCoworkPlace publishes policy provenance only after its durable commit.
// Failed writes leave memory unchanged so every refresh retries registration.
func (a *Agent) saveCoworkPlace(ctx context.Context, key placeKey, p placed) error {
	a.placeWriteMu.Lock()
	defer a.placeWriteMu.Unlock()
	a.mu.Lock()
	old, ok := a.places[key]
	a.mu.Unlock()
	if ok {
		p.others = mergeOthers(old.others, p.others)
		p.cands = encodeCandidates(append(candidates(old.cands), candidates(p.cands)...))
		if old.pl != p.pl && old.pl.Cwd != "" {
			p.others = mergeOthers(p.others, encodeOthers([]pathpolicy.Placement{old.pl}))
		}
		if old.how == localindex.PlacedByCoworkUnknown {
			p.how = old.how
		}
	}
	if err := a.store.SavePlacement(ctx, localindex.Placement{Agent: key.agent, SessionID: key.session, Placement: p.pl, How: p.how, CheckedAt: p.checked, Candidates: p.cands, OtherCwds: p.others}); err != nil {
		return err
	}
	if err := a.store.Sync(ctx); err != nil {
		return err
	}
	a.mu.Lock()
	a.places[key] = p
	a.mu.Unlock()
	return nil
}

func (a *Agent) coworkDirectory(dir string) bool {
	if a.cfg.CoworkRoot == "" {
		return false
	}
	if _, ok := under(a.cfg.CoworkRoot, dir); ok {
		return true
	}
	// The configured container may not exist yet. Its existing ancestors are
	// watched so creating it can trigger a full pass before the next sweep.
	if _, ok := under(dir, a.cfg.CoworkRoot); ok {
		return true
	}
	return false
}

// coworkMode applies the stored union even if the app metadata disappeared.
// The durable origin restricts only identified native session identities.
func (a *Agent) coworkMode(pv *policyView, t *target) (pathpolicy.Decision, bool) {
	keys, known := a.coworkCaptureScope(t)
	var d pathpolicy.Decision
	found, historicalUnknown := false, false
	for _, key := range keys {
		a.mu.Lock()
		pending := a.coworkPendingUnknown[key]
		historicalUnknown = historicalUnknown || pending
		a.mu.Unlock()
		found = found || pending
		p, ok := a.storedPlace(key)
		if !ok || !localindex.IsCoworkPlacement(p.how) {
			continue
		}
		found = true
		historicalUnknown = historicalUnknown || p.how == localindex.PlacedByCoworkUnknown
		next := a.decide(pv.pol, p)
		if next.Mode > d.Mode || next.Mode == d.Mode && next.Admin && !d.Admin {
			d = next
		}
	}
	if found {
		for _, path := range a.coworkUnregisteredPaths(t) {
			if path == "" {
				continue
			}
			next := pv.pol.DecideSubtree(a.resolve(path, "")).Decision
			if next.Mode > d.Mode {
				d = next
			}
		}
		if d.Mode < pathpolicy.Local {
			d.Mode = pathpolicy.Local
		}
		if historicalUnknown && pv.pol.Unplaceable == pathpolicy.Deny && d.Mode < pathpolicy.Deny {
			d = pathpolicy.Decision{Mode: pathpolicy.Deny, Admin: pv.pol.UnplaceableAdmin, Unplaceable: true}
		}
		return d, true
	}
	if known || a.coworkScopePresent(keys) {
		d := pathpolicy.Decision{Mode: pathpolicy.Local}
		for _, path := range a.coworkUnregisteredPaths(t) {
			next := pv.pol.DecideSubtree(a.resolve(path, "")).Decision
			if next.Mode > d.Mode {
				d = next
			}
		}
		return d, true
	}
	if a.cfg.CoworkRoot != "" {
		if _, ok := under(a.cfg.CoworkRoot, t.path); ok {
			return pathpolicy.Decision{Mode: pathpolicy.Local}, true
		}
	}
	return pathpolicy.Decision{}, false
}

func (a *Agent) coworkSafe(t *target) bool {
	if root := a.nativeEvidenceRoot(t.path); root != "" {
		return cowork.SafeFile(root, t.path)
	}
	return true
}

// coworkCaptureScope separates current readiness from historical uncertainty.
// Metadata-only unknown sessions do not taint future first controlled content.
func (a *Agent) coworkCaptureScope(t *target) ([]placeKey, bool) {
	a.mu.Lock()
	key, _ := t.placeKeyOf()
	root := t.root
	r := a.coworkResult
	if t.kind == kindCompanion {
		if parent := a.targets[t.parent]; parent != nil {
			root = parent.root
		}
	}
	a.mu.Unlock()
	if root == "" {
		root = a.nativeClaudeParent(t.path)
	}
	keys := []placeKey{key}
	if root != "" {
		keys = append(keys, placeKey{transcript.AgentClaude, root})
	}
	found, known := false, true
	a.mu.Lock()
	scopeError := a.coworkError != ""
	a.mu.Unlock()
	known = !scopeError
	for _, link := range r.IdentityLinks {
		if link.NativeSessionID == key.session || root != "" && link.NativeSessionID == root {
			found = true
			known = known && link.Mapping.Known()
		}
	}
	for _, entry := range r.Sessions {
		s := entry.Session
		if s.SessionID == key.session || root != "" && s.SessionID == root {
			found = true
			known = known && entry.Link.Mapping.Known()
		}
		for _, child := range s.Subagents {
			if "agent-"+child.AgentID == key.session {
				if root == "" {
					keys = append(keys, placeKey{transcript.AgentClaude, s.SessionID})
				}
				found = true
				known = known && entry.Link.Mapping.Known()
			}
		}
	}
	if !found && a.desktopCodeCoworkAlias(keys) {
		found = true
		known = false
	}
	return keys, found && known
}

func (a *Agent) coworkScopePresent(keys []placeKey) bool {
	if a.desktopCodeCoworkAlias(keys) {
		return true
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, key := range keys {
		for _, link := range a.coworkResult.IdentityLinks {
			if link.NativeSessionID == key.session {
				return true
			}
		}
		for _, entry := range a.coworkResult.Sessions {
			if entry.Session.SessionID == key.session {
				return true
			}
			for _, child := range entry.Session.Subagents {
				if "agent-"+child.AgentID == key.session {
					return true
				}
			}
		}
	}
	return false
}

// coworkHostPaths preserves logical grants and verified physical aliases,
// including missing descendants whose existing ancestor resolves physically.
func coworkHostPaths(link cowork.Link) []string {
	paths := link.Mapping.HostPaths()
	seen := map[string]bool{}
	for _, path := range paths {
		seen[path] = true
	}
	for _, path := range append([]string(nil), paths...) {
		physical := physicalPath(path)
		if physical != "" && !seen[physical] {
			paths = append(paths, physical)
			seen[physical] = true
		}
	}
	return paths
}

// coworkUnregisteredPaths detects incomplete durable scope registration,
// including failures extending an already registered session's folder union.
func (a *Agent) coworkUnregisteredPaths(t *target) []string {
	keys, _ := a.coworkCaptureScope(t)
	alias := a.desktopCodeCoworkAlias(keys)
	a.mu.Lock()
	defer a.mu.Unlock()
	var missing []string
	if alias {
		for _, key := range keys {
			if p, ok := a.places[key]; !ok || !localindex.IsCoworkPlacement(p.how) {
				missing = append(missing, "")
			}
		}
	}
	for _, key := range keys {
		p, ok := a.places[key]
		have := map[string]bool{p.pl.Cwd: true}
		for _, other := range decodeOthers(p.others) {
			have[other.Cwd] = true
		}
		check := func(link cowork.Link) {
			if !ok || !localindex.IsCoworkPlacement(p.how) {
				missing = append(missing, "")
			}
			for _, path := range coworkHostPaths(link) {
				if !have[path] {
					missing = append(missing, path)
				}
			}
		}
		for _, link := range a.coworkResult.IdentityLinks {
			if link.NativeSessionID == key.session {
				check(link)
			}
		}
		for _, entry := range a.coworkResult.Sessions {
			if entry.Session.SessionID == key.session {
				check(entry.Link)
			}
			for _, child := range entry.Session.Subagents {
				if "agent-"+child.AgentID == key.session {
					check(entry.Link)
				}
			}
		}
	}
	return missing
}

// taintCoworkEvidence commits uncertainty before unknown bytes are indexed.
// Once evidence was accepted without a complete mapping, a later metadata
// snapshot cannot establish the folder scope of that earlier work.
func (a *Agent) taintCoworkEvidence(ctx context.Context, t *target) error {
	keys, known := a.coworkCaptureScope(t)
	keys = a.coworkFamilyKeys(keys)
	for _, key := range keys {
		p, ok := a.storedPlace(key)
		a.mu.Lock()
		pending := a.coworkPendingUnknown[key]
		a.mu.Unlock()
		if pending && (!ok || p.how != localindex.PlacedByCoworkUnknown) {
			return fmt.Errorf("Cowork historical provenance is not durably registered")
		}
		if ok && p.how == localindex.PlacedByCoworkUnknown {
			known = false
		}
	}
	if len(a.coworkUnregisteredPaths(t)) > 0 {
		return fmt.Errorf("Cowork policy scope is not durably registered")
	}
	if a.coworkScopePresent(keys) {
		a.mu.Lock()
		scopeError := a.coworkError != ""
		a.mu.Unlock()
		if scopeError {
			return fmt.Errorf("Cowork policy scope registration is incomplete")
		}
		for _, key := range keys {
			p, ok := a.storedPlace(key)
			if !ok || !localindex.IsCoworkPlacement(p.how) {
				return fmt.Errorf("Cowork policy provenance is not durably registered")
			}
			a.mu.Lock()
			pending := a.coworkPendingUnknown[key]
			a.mu.Unlock()
			if pending && p.how != localindex.PlacedByCoworkUnknown {
				return fmt.Errorf("Cowork historical provenance is not durably registered")
			}
		}
	}
	if known {
		return nil
	}
	var sessions []string
	for _, key := range keys {
		p, ok := a.storedPlace(key)
		if ok && localindex.IsCoworkPlacement(p.how) {
			sessions = append(sessions, key.session)
		}
	}
	if len(sessions) == 0 {
		return nil
	}
	verified := make([]placeKey, 0, len(sessions))
	for _, session := range sessions {
		verified = append(verified, placeKey{transcript.AgentClaude, session})
	}
	return a.markCoworkHistoricalUnknown(ctx, verified)
}

// markCoworkHistoricalUnknown records verified historical uncertainty regardless
// of current mapping readiness. Callers hold captureScopeMu and supply identities
// backed by actual captures or validated server evidence, never metadata alone.
// Facts commit before compatibility placements are published or proof is purged.
// The caller enforces policy after this method releases placement locks.
func (a *Agent) markCoworkHistoricalUnknown(ctx context.Context, keys []placeKey) error {
	_, err := a.markCoworkHistoricalUnknownChanged(ctx, keys)
	return err
}

// markCoworkHistoricalUnknownChanged reports whether enforcement must revisit
// newly committed facts, changed origins, or a retried persistence operation.
func (a *Agent) markCoworkHistoricalUnknownChanged(ctx context.Context, keys []placeKey) (bool, error) {
	var native []placeKey
	for _, key := range keys {
		if key.agent == transcript.AgentClaude && key.session != "" {
			native = append(native, key)
		}
	}
	keys = a.coworkFamilyKeys(native)
	if len(keys) == 0 {
		return false, nil
	}
	sessions := make([]string, 0, len(keys))
	for _, key := range keys {
		sessions = append(sessions, key.session)
	}
	a.placeWriteMu.Lock()
	defer a.placeWriteMu.Unlock()
	newFacts, err := a.store.EnsureCoworkHistoricalUnknown(ctx, sessions)
	if err != nil {
		a.mu.Lock()
		if a.coworkHistoryFailures == nil {
			a.coworkHistoryFailures = map[placeKey]error{}
		}
		if a.coworkPendingUnknown == nil {
			a.coworkPendingUnknown = map[placeKey]bool{}
		}
		for _, key := range keys {
			a.coworkHistoryFailures[key] = err
			a.coworkPendingUnknown[key] = true
		}
		a.mu.Unlock()
		return true, err
	}
	// The committed fact is authoritative even if a compatibility write fails.
	a.mu.Lock()
	changed := newFacts
	for _, key := range keys {
		changed = changed || a.places[key].how != localindex.PlacedByCoworkUnknown || a.coworkHistoryFailures[key] != nil || a.coworkPendingUnknown[key]
	}
	if !changed {
		a.mu.Unlock()
		return false, nil
	}
	if a.coworkPendingUnknown == nil {
		a.coworkPendingUnknown = map[placeKey]bool{}
	}
	updates := make(map[placeKey]placed, len(keys))
	for _, key := range keys {
		delete(a.coworkHistoryFailures, key)
		a.coworkPendingUnknown[key] = true
		p := a.places[key]
		p.how = localindex.PlacedByCoworkUnknown
		a.places[key] = p
		updates[key] = p
	}
	a.mu.Unlock()
	for key, p := range updates {
		if err := a.store.SavePlacement(ctx, localindex.Placement{Agent: key.agent, SessionID: key.session, Placement: p.pl, How: p.how, CheckedAt: p.checked, Candidates: p.cands, OtherCwds: p.others}); err != nil {
			return true, err
		}
	}
	if err := a.store.Sync(ctx); err != nil {
		return true, err
	}
	a.mu.Lock()
	for _, key := range keys {
		delete(a.coworkPendingUnknown, key)
	}
	a.mu.Unlock()
	return true, nil
}

func (a *Agent) coworkFamilyKeys(keys []placeKey) []placeKey {
	a.mu.Lock()
	groups := a.coworkFamilies
	a.mu.Unlock()
	seen := map[placeKey]bool{}
	for _, key := range keys {
		seen[key] = true
	}
	for changed := true; changed; {
		changed = false
		for _, members := range groups {
			hit := false
			for session := range members {
				hit = hit || seen[placeKey{transcript.AgentClaude, session}]
			}
			if hit {
				for session := range members {
					key := placeKey{transcript.AgentClaude, session}
					if !seen[key] {
						seen[key] = true
						changed = true
					}
				}
			}
		}
	}
	out := make([]placeKey, 0, len(seen))
	for key := range seen {
		out = append(out, key)
	}
	return out
}

func (a *Agent) coworkHistoryPurgeError(keys []placeKey) error {
	keys = a.coworkFamilyKeys(keys)
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, key := range keys {
		if err := a.coworkHistoryFailures[key]; err != nil {
			return fmt.Errorf("Cowork historical fact must commit before purge: %w", err)
		}
	}
	return nil
}
