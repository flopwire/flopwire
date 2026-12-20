package devicebus

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/flopwire/flopwire/internal/bus"
	"github.com/flopwire/flopwire/internal/busproto"
	"github.com/flopwire/flopwire/internal/redact"
)

// Send sends a message from one of the device's sessions: through the
// server when one is configured, else into the local inbox. A refusal is a
// *busproto.Error with the server's codes either way.
func (b *Bus) Send(ctx context.Context, req busproto.SendRequest) (busproto.SendResponse, error) {
	if req.Wake && (strings.HasPrefix(strings.TrimSpace(req.To), "@") || req.RetryOf != "") {
		return busproto.SendResponse{}, badRequest("wake requires a session recipient and cannot be combined with retry_of")
	}
	if len(req.RetryOf) > 64 || strings.TrimSpace(req.RetryOf) != req.RetryOf {
		return busproto.SendResponse{}, badRequest("retry_of must be a message id of at most 64 bytes")
	}
	rawRefs, rawRepo := req.Refs, req.Repo
	cleanSend(&req)
	if b.Local() {
		// Without a server the path rules do not matter: the sender must
		// be live, so a session presence does not list yet is waited for.
		if req.FromSession != "" {
			// Live, not only known: sendLocal takes the sender from
			// presence, and Known can list a new session before the
			// cached presence does.
			live := func(sessionVerdict) bool { return b.inPresence(ctx, req.FromSession, req.FromAgent) }
			if v, err := b.waitPlaced(ctx, req.FromSession, req.FromAgent, live); err != nil {
				return busproto.SendResponse{}, err
			} else if v == sessionUnknown {
				return busproto.SendResponse{}, notIndexedYet(req.FromSession)
			}
		}
		if err := b.resolveRepo(ctx, &req); err != nil {
			return busproto.SendResponse{}, err
		}
		return b.sendLocal(ctx, req)
	}
	if err := b.checkSharedSend(ctx, req, rawRefs, rawRepo, true); err != nil {
		return busproto.SendResponse{}, err
	}
	if strings.HasPrefix(strings.TrimSpace(req.To), "@") {
		if err := b.resolveRepo(ctx, &req); err != nil {
			return busproto.SendResponse{}, err
		}
	}
	// The body and refs pass the device redactor before they leave the
	// machine (plan §4 "Redaction"), as transcript text does. Masks keep
	// the length, so the server's cap and duplicate check see the same
	// sizes; it finds nothing left to mask, so its counts come from here.
	counts := redactSend(&req)
	srv, _ := b.cfg.Connect()
	out, err := srv.Send(ctx, req)
	if isNotOnDevice(err) && b.mayAwaitReport(ctx, req.FromSession, req.FromAgent) {
		// The server has not had the session in a poll yet (a brand-new
		// session sends before its first presence report): report it
		// now and ask again, within PlaceWait. A refused send stores
		// nothing at the server.
		deadline := time.After(PlaceWait)
		reported := false
		for b.awaitReported(ctx, req.FromSession, req.FromAgent, deadline) {
			reported = true
			if err := b.checkSharedSend(ctx, req, rawRefs, rawRepo, false); err != nil {
				return busproto.SendResponse{}, err
			}
			if out, err = srv.Send(ctx, req); !isNotOnDevice(err) || !pause(ctx, deadline, reportRetryEvery) {
				break // the poll that reported it may not have reached the server yet: else again
			}
		}
		switch {
		case !reported:
			err = fail(http.StatusForbidden, busproto.CodeSessionNotOnDevice, "this device has not reported session %s to the team server yet", req.FromSession)
		case isNotOnDevice(err):
			// Refused after a poll reported it: another report will not
			// change that soon, so the next sends do not wait for one.
			b.mu.Lock()
			if b.refusedAfterReport == nil {
				b.refusedAfterReport = map[string]time.Time{}
			}
			now := b.cfg.Now()
			for k, until := range b.refusedAfterReport {
				if !now.Before(until) {
					delete(b.refusedAfterReport, k)
				}
			}
			b.refusedAfterReport[req.FromAgent+":"+req.FromSession] = now.Add(refusedAfterReportFor)
			b.mu.Unlock()
		}
	}
	if err == nil && len(counts) > 0 {
		if out.Redactions == nil {
			out.Redactions = map[string]int{}
		}
		for rule, n := range counts {
			out.Redactions[rule] += n
		}
	}
	return out, err
}

// PlacementPending identifies a local session whose current sharing policy
// could not be verified while checking a recipient or reference.
type PlacementPending struct {
	Session string
	// Epoch is an optional monotonic catalog epoch; nonzero advancement across
	// retries indicates external churn after progress.
	Epoch uint64
	// Confirm rechecks the local identities that triggered placement, even
	// when discovery no longer finds them by the original ref.
	Confirm func(context.Context) bool
}

func (p *PlacementPending) Error() string {
	return fmt.Sprintf("workspace policy for session %s is unresolved", p.Session)
}

const maxPlacementAttempts = 4

// checkSharedSend validates every session and repo the request can disclose.
func (b *Bus) checkSharedSend(ctx context.Context, req busproto.SendRequest, rawRefs []string, rawRepo string, wait bool) error {
	err := b.checkSendPolicy(ctx, req, rawRefs, rawRepo, wait)
	var pending *PlacementPending
	if !errors.As(err, &pending) {
		return err
	}
	if wait {
		confirms := []func(context.Context) bool{pending.Confirm}
		timer := time.NewTimer(PlaceWait)
		defer timer.Stop()
		for range maxPlacementAttempts {
			placed := b.requestPlacement(ctx, pending.Session)
			if placed == nil {
				break
			}
			timedOut := false
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-timer.C:
				timedOut = true
			case <-placed:
			}
			// The refresh may also have changed the sender, an earlier ref,
			// or the original envelope of a retry. Recheck the entire send.
			err = b.checkSendPolicy(ctx, req, rawRefs, rawRepo, false)
			if err == nil {
				allConfirmed := true
				for _, confirm := range confirms {
					if confirm == nil || !confirm(ctx) {
						allConfirmed = false
						break
					}
				}
				if allConfirmed {
					return nil
				}
				break
			}
			var next *PlacementPending
			if !errors.As(err, &next) {
				return err
			}
			progressed := next.Session != pending.Session || (next.Epoch != 0 && next.Epoch != pending.Epoch)
			pending = next
			confirms = append(confirms, next.Confirm)
			if timedOut || !progressed {
				break
			}
		}
	}
	return fail(http.StatusServiceUnavailable, busproto.CodePlacementPending, "%s; the message was not sent", pending)
}

func (b *Bus) checkSendPolicy(ctx context.Context, req busproto.SendRequest, rawRefs []string, rawRepo string, wait bool) error {
	if err := b.notWithheld(ctx, req.FromSession, req.FromAgent, wait); err != nil {
		return err
	}
	if req.RetryOf != "" {
		var raw string
		err := b.st.db.QueryRowContext(ctx, `SELECT envelope FROM devbus_messages WHERE id=?`, req.RetryOf).Scan(&raw)
		if err != nil && !isNoRows(err) {
			return err
		}
		if err == nil {
			var source busproto.Envelope
			if err := json.Unmarshal([]byte(raw), &source); err != nil {
				return err
			}
			if err := b.notWithheld(ctx, source.From, source.FromAgent, false); err != nil {
				return err
			}
			if err := b.namesNoWithheld(ctx, busproto.SendRequest{To: source.ToSession, Refs: source.Refs}, nil); err != nil {
				return err
			}
		}
	}
	if err := b.namesNoWithheld(ctx, req, rawRefs); err != nil {
		return err
	}
	if strings.HasPrefix(strings.TrimSpace(req.To), "@") {
		if rawRepo != req.Repo {
			return b.reposNotWithheld(ctx, rawRepo, req.Repo)
		}
		return b.reposNotWithheld(ctx, req.Repo)
	}
	return nil
}

// isNotOnDevice reports whether the server refused a session as not on
// the device.
func isNotOnDevice(err error) bool {
	var be *busproto.Error
	return errors.As(err, &be) && be.Code == busproto.CodeSessionNotOnDevice
}

// resolveRepo replaces an @user send's repo with the remote of the
// repository it names on this device (Config.RepoKey).
func (b *Bus) resolveRepo(ctx context.Context, req *busproto.SendRequest) error {
	b.mu.Lock()
	key := b.cfg.RepoKey
	b.mu.Unlock()
	repo := strings.TrimSpace(req.Repo)
	if key == nil || repo == "" || repo == "*" || !strings.HasPrefix(strings.TrimSpace(req.To), "@") {
		return nil
	}
	k, err := key(ctx, repo)
	if err != nil {
		return badRequest("%s", err.Error())
	}
	req.Repo = k
	return nil
}

// cleanSend drops control characters from a send's body (CleanText) and
// refs (CleanRef) before any check sees them.
func cleanSend(req *busproto.SendRequest) {
	req.Body = CleanText(req.Body)
	if len(req.Refs) > 0 {
		refs := make([]string, len(req.Refs))
		for i, r := range req.Refs {
			refs[i] = CleanRef(r)
		}
		req.Refs = refs
	}
}

// CleanRef is a ref as a send leaves the device: CleanText, then each
// newline and tab a space. A ref is an address on one line; with a
// newline in it, a reader that prints refs could show its tail as a line
// of its own, a header the sender forged (issue #71).
func CleanRef(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return ' '
		}
		return r
	}, CleanText(s))
}

// CleanText is s without control characters other than newline and tab:
// a CRLF or a lone CR becomes a newline, and every other C0 control, DEL
// and C1 control is dropped. JSON writes a C0 control as a six-byte \u
// escape, so a body of them grew six-fold in an inbox answer and one
// message could pass the MCP output budget (format.MaxOutput); what is
// left grows at most two-fold (a quote, a backslash, a newline, a tab,
// U+2028 and U+2029). A terminal would act on what was dropped, and no
// message needs it.
func CleanText(s string) string {
	clean := true
	for _, r := range s {
		if r != '\n' && r != '\t' && unicode.IsControl(r) {
			clean = false
			break
		}
	}
	if clean {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\r':
			return '\n'
		case r != '\n' && r != '\t' && unicode.IsControl(r):
			return -1
		}
		return r
	}, s)
}

// namesNoWithheld refuses a send whose recipient prefix or refs name a
// session the path rules keep off the server: the request would tell the
// server its id (issue #71). raw are the refs before CleanRef: a path
// with a tab or newline in a directory name is checked as written too, so
// an exact-path lookup still finds it.
func (b *Bus) namesNoWithheld(ctx context.Context, req busproto.SendRequest, raw []string) error {
	b.mu.Lock()
	withheld := b.cfg.Withheld
	b.mu.Unlock()
	if withheld == nil {
		return nil
	}
	check := func(what, ref string) error {
		ref = strings.TrimSpace(ref)
		if ref == "" {
			return nil
		}
		id, err := withheld(ctx, ref)
		if err != nil || id == "" {
			return err
		}
		return fail(http.StatusForbidden, busproto.CodeWithheldSession, "%s %q names session %s, which a path rule keeps off the server; nothing about it may reach the team server", what, ref, id)
	}
	if to := strings.TrimSpace(req.To); !strings.HasPrefix(to, "@") {
		if err := check("to", to); err != nil {
			return err
		}
	}
	for _, r := range req.Refs {
		if err := check("ref", r); err != nil {
			return err
		}
	}
	for _, r := range raw {
		if t := CleanText(r); t != CleanRef(r) {
			if err := check("ref", t); err != nil {
				return err
			}
		}
	}
	return nil
}

// reposNotWithheld refuses a request naming a repo the path rules keep
// off the server (Config.RepoWithheld): the request would tell the server
// its path or name (issue #71). "" and "*" name none.
func (b *Bus) reposNotWithheld(ctx context.Context, repos ...string) error {
	b.mu.Lock()
	withheld := b.cfg.RepoWithheld
	b.mu.Unlock()
	if withheld == nil {
		return nil
	}
	for _, r := range repos {
		r = strings.TrimSpace(r)
		if r == "" || r == "*" {
			continue
		}
		w, err := withheld(ctx, r)
		if err != nil {
			return err
		}
		if w {
			return fail(http.StatusForbidden, busproto.CodeWithheldRepo, "repo %q is kept off the server by a path rule; nothing about it may reach the team server", r)
		}
	}
	return nil
}

// redactSend masks secrets in a send's body and refs in place and counts
// them by rule.
func redactSend(req *busproto.SendRequest) map[string]int {
	counts := map[string]int{}
	mask := func(s string) string {
		masked, matches := redact.Redact([]byte(s))
		for _, m := range matches {
			counts[m.Rule]++
		}
		return string(masked)
	}
	req.Body = mask(req.Body)
	if len(req.Refs) > 0 {
		refs := make([]string, len(req.Refs))
		for i, r := range req.Refs {
			refs[i] = mask(r)
		}
		req.Refs = refs
	}
	return counts
}

// Peers lists live sessions: the organization's from the server, or the
// device's own without one.
func (b *Bus) Peers(ctx context.Context, q busproto.PeersQuery) (busproto.PeersResponse, error) {
	if b.Local() {
		return b.peersLocal(ctx, q)
	}
	if err := b.notWithheld(ctx, q.Session, "", false); err != nil {
		return busproto.PeersResponse{}, err
	}
	if err := b.reposNotWithheld(ctx, append(append(append([]string{q.Repo}, q.Roots...), q.Mains...), q.Remotes...)...); err != nil {
		return busproto.PeersResponse{}, err
	}
	srv, _ := b.cfg.Connect()
	return srv.Peers(ctx, q)
}

// Inbox lists a session's messages, received and sent, newest first.
func (b *Bus) Inbox(ctx context.Context, q busproto.InboxQuery) (busproto.InboxResponse, error) {
	if b.Local() {
		return b.inboxLocal(ctx, q)
	}
	if err := b.notWithheld(ctx, q.Session, q.Agent, true); err != nil {
		return busproto.InboxResponse{}, err
	}
	srv, _ := b.cfg.Connect()
	return srv.Inbox(ctx, q)
}

// PlaceWait bounds how long a request waits for a session the agent has
// not indexed, placed or reported yet. A var so tests can shorten it.
var PlaceWait = 2 * time.Second

// Allow time for the server to process the presence report before retrying.
const reportRetryEvery = 200 * time.Millisecond

// pause waits d, and reports false when ctx or the deadline ends first.
func pause(ctx context.Context, deadline <-chan time.Time, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-deadline:
		return false
	case <-t.C:
		return true
	}
}

// sessionVerdict is what the device knows of a session a request names.
type sessionVerdict int

const (
	sessionOK       sessionVerdict = iota
	sessionWithheld                // a path rule keeps it off the server
	sessionUnplaced                // its path rules are not decided yet
	sessionUnknown                 // not indexed on the device yet
)

// judge is the device's verdict on a session: a live one by presence;
// one that is not live (quiet past the live window, or not in presence
// yet) by Known.
func (b *Bus) judge(ctx context.Context, session, agent string) (sessionVerdict, error) {
	all, err := b.sessions(ctx)
	if err != nil {
		return 0, err
	}
	b.mu.Lock()
	check := b.checkPlacement
	known := b.cfg.Known
	b.mu.Unlock()
	var match []Session
	for _, s := range all {
		if s.SessionID == session && (agent == "" || s.Agent == agent) {
			if check != nil {
				s.Withheld, s.Unplaced = check(ctx, s)
			}
			match = append(match, s)
		}
	}
	if len(match) == 0 {
		if known != nil {
			stored, err := known(ctx, session)
			if err != nil {
				return 0, err
			}
			for _, s := range stored {
				if s.SessionID == session && (agent == "" || s.Agent == agent) {
					match = append(match, s)
				}
			}
		}
	}
	v := sessionUnknown
	if len(match) > 0 {
		v = sessionOK
	}
	for _, s := range match {
		switch {
		case s.Withheld && !s.Unplaced:
			return sessionWithheld, nil
		case s.Unplaced:
			v = sessionUnplaced
		}
	}
	return v, nil
}

// Nudge tells the bus a hook ran for session: when presence does not
// list it placed yet, the next presence is read fresh, and with a server
// a poll reports it now rather than at the next check. It never waits.
func (b *Bus) Nudge(session, agent string) {
	if session == "" {
		return
	}
	b.mu.Lock()
	listed := false
	for _, s := range b.presence.all {
		if s.SessionID == session && (agent == "" || s.Agent == agent) && !s.Unplaced {
			listed = true
		}
	}
	now := b.cfg.Now()
	ask := !listed && now.Sub(b.nudged) >= nudgeEvery
	if ask {
		b.presence, b.nudged = presenceCache{}, now
	}
	b.mu.Unlock()
	if ask {
		b.repollNow()
	}
}

// nudgeEvery bounds Nudge's repolls: a session presence never lists (one
// the agent does not track) would otherwise restart the server's long
// poll on every hook call. The presence check (PresenceEvery) still
// notices a session that appears later.
const nudgeEvery = time.Second

func (b *Bus) repollNow() {
	select {
	case b.repoll <- struct{}{}:
	default:
	}
}

// requestPlacement shares one bounded placement operation across callers.
func (b *Bus) requestPlacement(ctx context.Context, session string) <-chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	place := b.cfg.Place
	if place == nil {
		return nil
	}
	if finished := b.placing[session]; finished != nil {
		return finished
	}
	if b.placing == nil {
		b.placing = make(map[string]chan struct{})
	}
	finished := make(chan struct{})
	b.placing[session] = finished
	// Each caller can stop waiting independently.
	pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), PlaceWait)
	go func() {
		defer cancel()
		if err := place(pctx, session); err != nil && pctx.Err() == nil {
			b.log.Debug("devicebus: place session", "session", session, "err", err)
		}
		b.mu.Lock()
		delete(b.placing, session)
		b.invalidatePresenceLocked()
		close(finished)
		b.mu.Unlock()
	}()
	return finished
}

// waitPlaced rechecks when on-demand placement finishes. Discovery can also
// advance independently, so look again when the regular presence cache expires.
func (b *Bus) waitPlaced(ctx context.Context, session, agent string, done func(sessionVerdict) bool) (sessionVerdict, error) {
	v, err := b.judge(ctx, session, agent)
	if err != nil || done(v) {
		return v, err
	}
	placed := b.requestPlacement(ctx, session)
	deadline := time.NewTimer(PlaceWait)
	defer deadline.Stop()
	tick := time.NewTicker(presenceFresh)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return v, nil
		case <-deadline.C:
			// Discovery may have completed since the last presence check.
			return b.judge(ctx, session, agent)
		case <-placed:
			placed = nil
		case <-tick.C:
			// The normal presence TTL bounds refreshes by concurrent waiters.
		}
		if v, err = b.judge(ctx, session, agent); err != nil || done(v) {
			return v, err
		}
	}
}

// inPresence reports whether presence (as sessions reads it) lists
// session.
func (b *Bus) inPresence(ctx context.Context, session, agent string) bool {
	all, err := b.sessions(ctx)
	return err == nil && slices.ContainsFunc(all, func(s Session) bool {
		return s.SessionID == session && (agent == "" || s.Agent == agent)
	})
}

// notIndexedYet is the refusal of a session the device does not know.
func notIndexedYet(session string) *busproto.Error {
	return fail(http.StatusForbidden, busproto.CodeSessionNotOnDevice, "session %s is not indexed on this device yet", session)
}

// notWithheld refuses to name a session in a request to the server unless
// the device knows it and the path rules let it reach the server: the
// request would tell the server its id (and a send, its body). A session
// the device does not know at all is refused too: its path rules cannot
// be judged, and the server would refuse it anyway, but only after the id
// and body left. With wait, a session not indexed or placed yet is waited
// for (waitPlaced) first.
func (b *Bus) notWithheld(ctx context.Context, session, agent string, wait bool) error {
	if session == "" {
		return nil
	}
	var v sessionVerdict
	var err error
	if wait {
		v, err = b.waitPlaced(ctx, session, agent, func(v sessionVerdict) bool { return v == sessionOK || v == sessionWithheld })
	} else {
		v, err = b.judge(ctx, session, agent)
	}
	if err != nil {
		return err
	}
	switch v {
	case sessionWithheld:
		return fail(http.StatusForbidden, busproto.CodeSessionNotOnDevice, "session %s is kept off the server by a path rule; it cannot use messaging", session)
	case sessionUnplaced:
		return fail(http.StatusForbidden, busproto.CodeSessionNotOnDevice, "workspace policy for session %s has not been resolved on this device yet", session)
	case sessionUnknown:
		return notIndexedYet(session)
	}
	return nil
}

// refusedAfterReportFor is how long a sender the server refused after a
// poll reported it sends without waiting for another report.
const refusedAfterReportFor = time.Minute

// mayAwaitReport reports whether a send the server refused as not on the
// device may wait for a poll to report the sender: fresh presence reports
// it to the server (a session the device knows only by Known, or past
// MaxPresence, no poll reports), and the server has not refused it lately
// after a poll had reported it.
func (b *Bus) mayAwaitReport(ctx context.Context, session, agent string) bool {
	b.mu.Lock()
	until, refused := b.refusedAfterReport[agent+":"+session]
	b.invalidatePresenceLocked()
	b.mu.Unlock()
	if refused && b.cfg.Now().Before(until) {
		return false
	}
	all, err := b.sessions(ctx)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(b.serverPresence(ctx, all), func(s busproto.PresenceSession) bool {
		return s.SessionID == session && (agent == "" || s.Agent == agent)
	})
}

// awaitReported waits, up to the deadline, until a poll has reported
// session to the server, asking once for one now (Nudge's repoll) when
// the last poll did not. It reports whether one has.
func (b *Bus) awaitReported(ctx context.Context, session, agent string, deadline <-chan time.Time) bool {
	asked := false
	for {
		b.mu.Lock()
		polled, reported := b.polled, b.reported
		b.mu.Unlock()
		if slices.ContainsFunc(reported, func(s busproto.PresenceSession) bool {
			return s.SessionID == session && (agent == "" || s.Agent == agent)
		}) {
			return true
		}
		if !asked {
			asked = true
			b.mu.Lock()
			b.invalidatePresenceLocked()
			b.mu.Unlock()
			b.repollNow()
		}
		select {
		case <-ctx.Done():
			return false
		case <-deadline:
			return false
		case <-polled:
		}
	}
}

func fail(status int, code, format string, args ...any) *busproto.Error {
	return &busproto.Error{Status: status, Code: code, Detail: fmt.Sprintf(format, args...)}
}

func badRequest(format string, args ...any) *busproto.Error {
	return fail(http.StatusBadRequest, busproto.CodeBadRequest, format, args...)
}

// newID is a message id as the server makes them: "m" and 16 hex digits.
func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "m" + hex.EncodeToString(b[:])
}

// sendInput is a send request checked and redacted, as the server does
// (internal/bus Send): the same caps, the same redactor.
type sendInput struct {
	intent     busproto.Intent
	to, body   string
	sha        []byte
	refs       []string
	replyTo    string
	repo       string
	redactions map[string]int
}

func checkSend(req busproto.SendRequest) (sendInput, error) {
	var in sendInput
	intent, err := busproto.ParseIntent(req.Intent)
	if err != nil {
		return in, badRequest("%s", err.Error())
	}
	to := strings.TrimSpace(req.To)
	switch {
	case to == "":
		return in, badRequest("to is required: a session id prefix or @user")
	case strings.TrimSpace(req.Body) == "":
		return in, badRequest("body is required")
	case len(req.Body) > busproto.MaxBodyBytes:
		return in, badRequest("body is %d bytes; the cap is %d (send longer material by ref)", len(req.Body), busproto.MaxBodyBytes)
	case !utf8.ValidString(req.Body):
		return in, badRequest("body must be UTF-8")
	case len(req.Refs) > busproto.MaxRefs:
		return in, badRequest("at most %d refs", busproto.MaxRefs)
	case len(req.ReplyTo) > 64 || len(req.Repo) > 4096:
		return in, badRequest("reply_to or repo is too long")
	}
	in.redactions = map[string]int{}
	for _, r := range req.Refs {
		r = strings.TrimSpace(r)
		if r == "" || len(r) > busproto.MaxRefBytes || !utf8.ValidString(r) {
			return in, badRequest("a ref is an archive address of at most %d bytes", busproto.MaxRefBytes)
		}
		masked, matches := redact.Redact([]byte(r))
		for _, m := range matches {
			in.redactions[m.Rule]++
		}
		in.refs = append(in.refs, string(masked))
	}
	masked, matches := redact.Redact([]byte(req.Body))
	for _, m := range matches {
		in.redactions[m.Rule]++
	}
	sum := sha256.Sum256(masked)
	in.intent, in.to, in.body, in.sha = intent, to, string(masked), sum[:]
	in.replyTo, in.repo = strings.TrimSpace(req.ReplyTo), strings.TrimSpace(req.Repo)
	return in, nil
}

// localUserID is the user id local envelopes carry.
func (b *Bus) localUserID() string { return "local:" + b.cfg.User }

// isLocalUser reports whether an @address names the device's person.
func (b *Bus) isLocalUser(name string) bool {
	name = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(name), "@"))
	return strings.EqualFold(name, b.cfg.User) || name == b.localUserID()
}

// eligible is the server's @user rule (internal/bus): a session on the
// repo the message is routed by, or any session while none of the
// person's live sessions is on it. The sender is never eligible.
func eligible(toRepo string, from busproto.Envelope, v Session, all []Session) bool {
	if v.SessionID == from.From && v.Agent == from.FromAgent {
		return false
	}
	if toRepo == "" {
		return true
	}
	best := 0
	for _, o := range all {
		best = max(best, bus.RouteTier(toRepo, o.Repo, o.Remote))
	}
	return bus.RouteTier(toRepo, v.Repo, v.Remote) >= best
}

// pickLocal chooses the session a local @user message goes to, in the
// order claimOrder uses with a server.
func pickLocal(e busproto.Envelope, all []Session) (Session, bool) {
	var ok []Session
	for _, v := range all {
		if eligible(e.ToRepo, e, v, all) {
			ok = append(ok, v)
		}
	}
	if len(ok) == 0 {
		return Session{}, false
	}
	ids := make([]string, len(ok))
	for i, v := range ok {
		ids[i] = v.SessionID
	}
	first := claimOrder(busproto.Claimable{Message: e, Sessions: ids}, ok)[0]
	for _, v := range ok {
		if v.SessionID == first {
			return v, true
		}
	}
	return Session{}, false
}

// resolveLocal resolves a session id prefix among the device's sessions:
// live ones (presence) and the ones it holds (Known). One session is one
// (id, agent); a live row describes it over a stored one.
func (b *Bus) resolveLocal(ctx context.Context, prefix string, live []Session) (Session, bool, error) {
	if len(prefix) < busproto.MinPrefix || len(prefix) > 256 || strings.ContainsAny(prefix, " \t\r\n") {
		return Session{}, false, badRequest("to: a session id prefix of at least %d characters, or @user", busproto.MinPrefix)
	}
	type key struct{ id, agent string }
	var order []key
	found := map[key]Session{}
	isLive := map[key]bool{}
	for _, s := range live {
		if strings.HasPrefix(s.SessionID, prefix) {
			k := key{s.SessionID, s.Agent}
			if _, ok := found[k]; !ok {
				order = append(order, k)
			}
			found[k], isLive[k] = s, true
		}
	}
	b.mu.Lock()
	known := b.cfg.Known
	b.mu.Unlock()
	if known != nil {
		stored, err := known(ctx, prefix)
		if err != nil {
			return Session{}, false, err
		}
		for _, s := range stored {
			k := key{s.SessionID, s.Agent}
			if _, ok := found[k]; !ok {
				order = append(order, k)
				found[k] = s
			}
		}
	}
	switch len(order) {
	case 0:
		return Session{}, false, fail(http.StatusNotFound, busproto.CodeUnknownRecipient, "no session id starts with %s; flopwire peers lists live sessions", prefix)
	case 1:
		return found[order[0]], isLive[order[0]], nil
	}
	e := fail(http.StatusConflict, busproto.CodeAmbiguousRecipient, "%s matches %d sessions; use a longer prefix", prefix, len(order))
	slices.SortFunc(order, func(x, y key) int { return strings.Compare(x.id+x.agent, y.id+y.agent) })
	for i, k := range order {
		if i == 10 {
			break
		}
		s := found[k]
		e.Candidates = append(e.Candidates, busproto.Candidate{Session: s.SessionID, Agent: s.Agent, User: b.cfg.User, Repo: s.Repo, Branch: s.Branch, Title: s.Title, Live: isLive[k]})
	}
	return Session{}, false, e
}

// sendLocal routes a message between the device's own sessions: the
// server's checks, limits and envelope, stored straight into the local
// inbox. Every message is from the user's own session (sender own).
func (b *Bus) sendLocal(ctx context.Context, req busproto.SendRequest) (busproto.SendResponse, error) {
	var out busproto.SendResponse
	in, err := checkSend(req)
	if err != nil {
		return out, err
	}
	live, err := b.sessions(ctx)
	if err != nil {
		return out, err
	}
	fromID, fromAgent := strings.TrimSpace(req.FromSession), strings.TrimSpace(req.FromAgent)
	if fromID == "" {
		return out, badRequest("a session id is required")
	}
	var from *Session
	for i, s := range live {
		if s.SessionID == fromID && (fromAgent == "" || s.Agent == fromAgent) {
			if from != nil && from.Agent != s.Agent {
				return out, badRequest("session %s exists for %s and %s: name the agent", fromID, from.Agent, s.Agent)
			}
			from = &live[i]
		}
	}
	if from == nil {
		return out, fail(http.StatusForbidden, busproto.CodeSessionNotOnDevice, "session %s is not live on this device", fromID)
	}
	now := b.cfg.Now().UTC().Truncate(time.Microsecond)
	e := busproto.Envelope{WakeRequested: req.Wake, ID: newID(), From: from.SessionID, FromAgent: from.Agent, User: b.cfg.User, UserID: b.localUserID(),
		Repo: from.Repo, Branch: from.Branch, Sender: busproto.SenderOwn, Intent: in.intent, Body: in.body, Refs: in.refs,
		Sent: now, ExpiresAt: now.Add(busproto.DefaultTTL), ToUser: b.cfg.User, ToUserID: b.localUserID()}
	var to Session
	toKey := ""
	if strings.HasPrefix(in.to, "@") {
		if !b.isLocalUser(in.to) {
			return out, fail(http.StatusNotFound, busproto.CodeUnknownRecipient, "no person matches %s: without a server only @%s (this device's user) can be addressed", in.to, b.cfg.User)
		}
		e.Addressed, toKey = "user", "user"
		e.ToRepo = bus.RouteRepo(in.repo, from.Repo, from.Remote)
		out.To = busproto.Recipient{User: b.cfg.User, UserID: b.localUserID(), Repo: e.ToRepo}
		for _, v := range live {
			if eligible(e.ToRepo, e, v, live) {
				out.To.Live = true
				out.To.Busy = out.To.Busy || v.Busy
			}
		}
		// Taken now when a session may have it; else the loop gives it to
		// the first eligible session that appears (runLocal).
		if v, ok := pickLocal(e, live); ok {
			to = v
		}
	} else {
		// A cloud session of the person is addressable too; an @user
		// message never goes to one.
		v, isLive, err := b.resolveLocal(ctx, in.to, append(slices.Clone(live), b.CloudSessions()...))
		if err != nil {
			return out, err
		}
		if v.SessionID == from.SessionID && v.Agent == from.Agent {
			return out, badRequest("a session cannot message itself")
		}
		if req.Wake && (!isLive || v.Cloud || !v.WakeSupported) {
			return out, badRequest("wake requires your own live session with wake_supported=true; no message was sent")
		}
		to, toKey = v, "session:"+v.Agent+":"+v.SessionID
		e.Addressed = "session"
		out.To = busproto.Recipient{WakeSupported: v.WakeSupported, Session: v.SessionID, Agent: v.Agent, User: b.cfg.User, UserID: b.localUserID(), Repo: v.Repo, Branch: v.Branch, Live: isLive, Busy: isLive && v.Busy, Cloud: v.Cloud, IdleSince: v.IdleSince, IdleKnown: busproto.IdleAge(v.Busy, v.IdleSince, now) != nil, IdleSeconds: busproto.IdleAge(v.Busy, v.IdleSince, now)}
	}
	e.ToSession, e.ToAgent = to.SessionID, to.Agent
	var refusal *busproto.Error
	err = inTx(ctx, b.st.db, func(tx *sql.Tx) error {
		e.ThreadID = e.ID
		if req.RetryOf != "" {
			source, replay, retryErr := b.localRetry(ctx, tx, req.RetryOf, e, in)
			if retryErr != nil {
				return retryErr
			}
			if replay != nil {
				out = *replay
				return nil
			}
			e.RetryOf, e.ThreadID = source.ID, source.ThreadID
			if !out.To.Live {
				e.Admission = busproto.AdmissionNextResume
			}
		}
		if refusal, err = b.checkLocal(ctx, tx, &e, in, toKey, now); err != nil {
			return err
		}
		state := initialMessageState(e)
		if refusal != nil {
			state = string(busproto.StateRefused)
		}
		var seq int64
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(max(seq),0)+1 FROM devbus_messages WHERE origin='local'`).Scan(&seq); err != nil {
			return err
		}
		e.Seq = seq
		raw, err := json.Marshal(e)
		if err != nil {
			return err
		}
		reason := ""
		if refusal != nil {
			reason = refusal.Code
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO devbus_messages(id,origin,seq,to_session,to_agent,from_session,from_agent,thread_id,to_key,body_sha,envelope,state,reason,created_at,expires_at)
			VALUES(?,'local',?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			e.ID, seq, e.ToSession, e.ToAgent, e.From, e.FromAgent, e.ThreadID, toKey, in.sha, string(raw), string(state), reason, ms(now), ms(e.ExpiresAt))
		if err == nil && refusal == nil && req.RetryOf != "" {
			_, err = tx.ExecContext(ctx, `INSERT INTO devbus_retries(source_id,successor_id) VALUES(?,?)`, req.RetryOf, e.ID)
		}
		return err
	})
	if err != nil {
		return busproto.SendResponse{}, err
	}
	if out.Replayed {
		return out, nil
	}
	if refusal != nil {
		refusal.MessageID = e.ID
		return busproto.SendResponse{}, refusal
	}
	out.WakeRequested = req.Wake
	out.RetryOf, out.Admission = e.RetryOf, e.Admission
	out.ID, out.ThreadID, out.State, out.Sender, out.Intent, out.Sent, out.ExpiresAt = e.ID, e.ThreadID, busproto.StateQueued, e.Sender, e.Intent, e.Sent, e.ExpiresAt
	if len(in.redactions) > 0 {
		out.Redactions = in.redactions
	}
	return out, nil
}

// localCounted is the server's counted (internal/bus): the hourly sender
// ceilings count refused sends too, so an agent looping on a refusal
// reaches them, but not a refusal by one of those ceilings.
const localCounted = ` AND (state<>'refused' OR reason NOT IN ('` + busproto.CodeSessionRate + `','` + busproto.CodeDeviceRate + `','` + busproto.CodeUserRate + `'))`

// checkLocal applies reply_to and the server's loop and volume limits
// (plan §3) to the local inbox. A refusal is returned, not failed: the
// message is still stored, as refused, so the sender's inbox lists it.
func (b *Bus) checkLocal(ctx context.Context, tx *sql.Tx, e *busproto.Envelope, in sendInput, toKey string, now time.Time) (*busproto.Error, error) {
	if in.replyTo != "" {
		var thread, raw string
		err := tx.QueryRowContext(ctx, `SELECT thread_id,envelope FROM devbus_messages WHERE id=? AND origin='local' AND state<>'refused'`, in.replyTo).Scan(&thread, &raw)
		if isNoRows(err) {
			return nil, fail(http.StatusNotFound, busproto.CodeNotFound, "reply_to %s: no such message sent or received by you", in.replyTo)
		}
		if err != nil {
			return nil, err
		}
		var parent busproto.Envelope
		if err := json.Unmarshal([]byte(raw), &parent); err != nil {
			return nil, err
		}
		e.ThreadID, e.ReplyTo = thread, in.replyTo
		if parent.Intent == busproto.IntentDone {
			return fail(http.StatusConflict, busproto.CodeReplyToDone, "%s closed its thread (intent done); it must not be answered", in.replyTo), nil
		}
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM devbus_messages WHERE origin='local' AND from_session=? AND created_at>? AND state<>'refused'
		AND body_sha=? AND to_key=? AND id NOT IN (
            WITH RECURSIVE ancestry(id) AS (
                SELECT id FROM devbus_messages WHERE id=? AND ?<>'' AND origin='local' AND state='undelivered' AND reason='session_ended'
                UNION SELECT r.source_id FROM devbus_retries r JOIN ancestry a ON r.successor_id=a.id
                JOIN devbus_messages m ON m.id=r.source_id AND m.origin='local' AND m.state='undelivered' AND m.reason='session_ended'
            ) SELECT id FROM ancestry
        )`, e.From, ms(now.Add(-busproto.DuplicateWindow)), in.sha, toKey, e.RetryOf, e.RetryOf).Scan(&n); err != nil {
		return nil, err
	}
	if n > 0 {
		return fail(http.StatusConflict, busproto.CodeDuplicate, "dropped: this session sent the same text to the same recipient in the last %s", busproto.DuplicateWindow), nil
	}
	// Every local message is this device's: the server's per-device
	// ceiling (#51) bounds them all. The per-person ceiling is above it,
	// and without a server the person has only this device.
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM devbus_messages WHERE origin='local' AND created_at>?`+localCounted,
		ms(now.Add(-time.Hour))).Scan(&n); err != nil {
		return nil, err
	}
	if n >= busproto.DevicePerHour {
		return fail(http.StatusTooManyRequests, busproto.CodeDeviceRate, "this device sent %d messages in the last hour; the limit is %d", n, busproto.DevicePerHour), nil
	}
	// Undelivered messages to the recipient: to the session, @user ones a
	// session has taken included (the server's SessionPendingSQL), or,
	// for @user, those no session has taken yet (UserPendingSQL).
	var err error
	if e.Addressed == "session" {
		err = tx.QueryRowContext(ctx, `SELECT count(*) FROM devbus_messages WHERE origin='local' AND to_session=? AND to_agent=? AND state IN ('queued','waiting_resume','leased') AND expires_at>?`,
			e.ToSession, e.ToAgent, ms(now)).Scan(&n)
	} else {
		err = tx.QueryRowContext(ctx, `SELECT count(*) FROM devbus_messages WHERE origin='local' AND to_key='user' AND to_session='' AND state IN ('queued','waiting_resume','leased') AND expires_at>?`,
			ms(now)).Scan(&n)
	}
	if err != nil {
		return nil, err
	}
	if n >= busproto.MaxUndelivered {
		return fail(http.StatusConflict, busproto.CodeRecipientFull, "the recipient has %d undelivered messages; the limit is %d", n, busproto.MaxUndelivered), nil
	}
	return nil, nil
}

// claimLocal gives each local @user message no session has taken to an
// eligible live session, as a claim would with a server.
func (b *Bus) claimLocal(ctx context.Context, live []Session) error {
	rows, err := b.st.db.QueryContext(ctx, `SELECT envelope FROM devbus_messages WHERE origin='local' AND to_session='' AND state='queued' AND expires_at>?`, ms(b.cfg.Now()))
	if err != nil {
		return err
	}
	waiting, err := decodeEnvelopes(rows)
	if err != nil {
		return err
	}
	for _, e := range waiting {
		v, ok := pickLocal(e, live)
		if !ok {
			continue
		}
		e.ToSession, e.ToAgent = v.SessionID, v.Agent
		raw, err := json.Marshal(e)
		if err != nil {
			return err
		}
		if _, err := b.st.db.ExecContext(ctx, `UPDATE devbus_messages SET to_session=?, to_agent=?, envelope=? WHERE id=? AND to_session=''`,
			v.SessionID, v.Agent, string(raw), e.ID); err != nil {
			return err
		}
	}
	return nil
}

// runLocal keeps local @user messages moving to sessions as they appear,
// and drops what passed its retention.
func (b *Bus) runLocal(ctx context.Context) {
	tick := time.NewTicker(b.cfg.PresenceEvery)
	defer tick.Stop()
	purge := time.NewTicker(time.Minute)
	defer purge.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-purge.C:
			if err := b.st.purge(ctx, b.cfg.Now()); err != nil && ctx.Err() == nil {
				b.log.Warn("devicebus: purge", "err", err)
			}
		case <-tick.C:
			b.expireLeases(ctx)
			live, err := b.sessions(ctx)
			b.settleEnded(ctx)
			if err != nil {
				if ctx.Err() == nil {
					b.log.Warn("devicebus: presence", "err", err)
				}
				continue
			}
			b.setStatus(func(s *Status) { s.Sessions = len(live) })
			if err := b.claimLocal(ctx, live); err != nil && ctx.Err() == nil {
				b.log.Warn("devicebus: local routing", "err", err)
			}
		}
	}
}

// peersLocal lists the device's live sessions and its person's cloud
// sessions, the calling one left out, busy first.
func (b *Bus) peersLocal(ctx context.Context, q busproto.PeersQuery) (busproto.PeersResponse, error) {
	live, err := b.sessions(ctx)
	if err != nil {
		return busproto.PeersResponse{}, err
	}
	host, _ := os.Hostname()
	now := b.cfg.Now()
	out := busproto.PeersResponse{Peers: []busproto.Peer{}}
	for _, s := range append(slices.Clone(live), b.CloudSessions()...) {
		repoOK := bus.RepoMatches(q.Repo, q.Roots, q.Mains, q.Remotes, s.Repo, s.Main, s.Remote)
		if s.Cloud {
			repoOK = bus.CloudRepoMatches(q.Repo, q.Roots, s.Repo)
		}
		if s.SessionID == q.Session || !repoOK || (q.Agent != "" && !strings.EqualFold(q.Agent, s.Agent)) ||
			(q.User != "" && !b.isLocalUser(q.User)) {
			continue
		}
		p := busproto.Peer{WakeSupported: s.WakeSupported, Session: s.SessionID, Agent: s.Agent, User: b.cfg.User, UserID: b.localUserID(), UserName: b.cfg.User,
			Device: host, Repo: s.Repo, Remote: s.Remote, Main: s.Main, Branch: s.Branch, Title: s.Title, Busy: s.Busy, Own: true, Cloud: s.Cloud, SeenAt: now, IdleSince: s.IdleSince, IdleKnown: busproto.IdleAge(s.Busy, s.IdleSince, now) != nil, IdleSeconds: busproto.IdleAge(s.Busy, s.IdleSince, now)}
		if s.Cloud {
			p.Device = ""
		}
		out.Peers = append(out.Peers, p)
	}
	slices.SortFunc(out.Peers, func(a, b busproto.Peer) int {
		if a.Busy != b.Busy {
			if a.Busy {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Session, b.Session)
	})
	return out, nil
}

// inboxLocal lists a session's local messages, received and sent, newest
// first, in the server's page shape.
func (b *Bus) inboxLocal(ctx context.Context, q busproto.InboxQuery) (busproto.InboxResponse, error) {
	out := busproto.InboxResponse{Messages: []busproto.InboxItem{}}
	limit := q.Limit
	switch {
	case limit == 0:
		limit = busproto.InboxDefaultLimit
	case limit < 0 || limit > busproto.InboxMaxLimit:
		return out, badRequest("limit: 1 to %d", busproto.InboxMaxLimit)
	}
	session := strings.TrimSpace(q.Session)
	if session == "" {
		return out, badRequest("a session id is required")
	}
	beforeAt, beforeID := int64(1<<62), ""
	if q.Before != "" {
		ts, id, ok := strings.Cut(q.Before, "|")
		t, err := time.Parse(time.RFC3339Nano, ts)
		if !ok || err != nil || id == "" {
			return out, badRequest("before: a next value from an earlier page")
		}
		beforeAt, beforeID = ms(t), id
	}
	rows, err := b.st.db.QueryContext(ctx, `SELECT m.envelope,m.state,m.reason,m.delivered_at,m.read_at,
			COALESCE(w.outcome,''),COALESCE(w.reason,''),w.attempted_at,
			CASE WHEN m.to_session=? AND (?='' OR m.to_agent=?) AND NOT (m.from_session=? AND (?='' OR m.from_agent=?)) THEN 'received' ELSE 'sent' END
		FROM devbus_messages m LEFT JOIN devbus_wakes w ON w.message_id=m.id
		WHERE m.origin='local' AND (
			(m.to_session=? AND (?='' OR m.to_agent=?) AND m.state<>'refused' AND NOT ?)
			OR (m.from_session=? AND (?='' OR m.from_agent=?)))
		AND (?='' OR m.thread_id=?) AND (m.created_at<? OR (m.created_at=? AND m.id<?))
		ORDER BY m.created_at DESC, m.id DESC LIMIT ?`,
		session, q.Agent, q.Agent, session, q.Agent, q.Agent,
		session, q.Agent, q.Agent, q.SentOnly,
		session, q.Agent, q.Agent,
		q.Thread, q.Thread, beforeAt, beforeAt, beforeID, limit+1)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	now := b.cfg.Now()
	for rows.Next() {
		var raw, state, reason, wakeOutcome, wakeReason, dir string
		var delivered, read, wakeAt sql.NullInt64
		if err := rows.Scan(&raw, &state, &reason, &delivered, &read, &wakeOutcome, &wakeReason, &wakeAt, &dir); err != nil {
			return out, err
		}
		var it busproto.InboxItem
		if err := json.Unmarshal([]byte(raw), &it.Envelope); err != nil {
			return out, err
		}
		if state == "leased" || state == waitingResume {
			state = string(busproto.StateQueued) // a lease is not a delivery yet; the server shows it queued too
		}
		it.Direction, it.State, it.Reason = dir, busproto.State(state), reason
		if wakeOutcome == busproto.WakeOutcomeSubmitted || wakeOutcome == busproto.WakeOutcomeFailed {
			it.WakeOutcome, it.WakeReason = wakeOutcome, wakeReason
			if wakeAt.Valid {
				t := time.UnixMilli(wakeAt.Int64).UTC()
				it.WakeAt = &t
			}
		}
		if delivered.Valid {
			t := time.UnixMilli(delivered.Int64).UTC()
			it.DeliveredAt = &t
		}
		if it.State == busproto.StateDelivered && read.Valid {
			// A sighting while leased (markRead) shows from the delivery on.
			t := time.UnixMilli(read.Int64).UTC()
			it.State, it.ReadAt = busproto.StateRead, &t
		}
		if it.State == busproto.StateQueued && !now.Before(it.ExpiresAt) {
			it.State = busproto.StateExpired
		}
		out.Messages = append(out.Messages, it)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	if len(out.Messages) > limit {
		out.Messages = out.Messages[:limit]
		last := out.Messages[limit-1]
		out.Next = last.Sent.UTC().Format(time.RFC3339Nano) + "|" + last.ID
	}
	return out, nil
}
