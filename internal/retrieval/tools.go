package retrieval

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/flopwire/flopwire/internal/retrieval/format"
	"github.com/flopwire/flopwire/internal/retrieval/grep"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// maxCandidates bounds the rows one grep reads and verifies.
const maxCandidates = 200000

// Unindexed session scans bound both verification work and body bytes.
const grepSessionScanRows = 20000
const grepSessionScanBytes = 32 << 20

func pageLimit(n int) int {
	switch {
	case n <= 0:
		return DefaultLimit
	case n > MaxLimit:
		return MaxLimit
	}
	return n
}

// Grep answers a grep query with the local index's semantics
// (internal/retrieval/grep): an RE2 pattern, multi-line, or a literal;
// messages newest first, every matching line with context, identical
// texts collapsed, -m and the offset applied, and totals for the footer.
// Whole literal alternatives or the planner's required trigrams select
// candidates through pg_trgm, and Go's regexp verifies each one. A pattern
// with no usable text-index constraint requires an explicit session and uses
// a bounded filtered scan.
//
// The query budget (the context's deadline, else DefaultBudget) bounds the
// scan; when it runs out, the hits verified so far come back with a reason.
func (s *Store) Grep(ctx context.Context, gq format.GrepQuery, f format.Filters) (*format.Page, error) {
	if gq.Continue || gq.Cursor != "" {
		return s.continueGrep(ctx, gq, f)
	}
	if gq.Pattern == "" {
		return nil, fmt.Errorf("%w: pattern is empty", ErrBadRequest)
	}
	plan, err := grep.Compile(gq)
	if err != nil {
		return nil, err
	}
	if err := s.resolveFilterSession(ctx, &f); err != nil {
		return nil, err
	}
	if err := s.resolveFilterRepo(ctx, &f); err != nil {
		return nil, err
	}
	if gq.Sort, err = format.SortFor("grep", f.Sort); err != nil {
		return nil, err
	}
	gq.Limit = pageLimit(gq.Limit)
	q := &query{}
	var cond string
	if !gq.Fixed {
		cond = literalRegexpCond(q, plan.Re)
		if cond == "" {
			cond = requiredRegexpCond(q, plan.Re)
		}
		if cond == "" {
			cond = trigramCond(q, plan.Query)
		}
	} else if likeIndexable(gq.Pattern) {
		// pg_trgm narrows the whole substring itself, including short
		// words next to a space or punctuation ("go to"), which the
		// planner's 3-character runs leave out.
		cond = "m.text ILIKE " + q.arg("%"+likeEscape(gq.Pattern)+"%")
	}
	unindexed := cond == ""
	page := &format.Page{Hits: []format.Hit{}, Offset: gq.Offset, Exact: true}
	switch cond {
	case "false":
		return page, nil
	case "":
		if f.Session == "" {
			return nil, fmt.Errorf("%w: the text index cannot narrow every alternative of this pattern; specify a session for a bounded scan, use fixed_strings if you intended one literal string, or add an indexable literal to each alternative (escape dots for literal versions)", ErrBadRequest)
		}
		page.Notes = append(page.Notes, "unindexed: scanning messages in the selected session and its permitted subagents with the original pattern")
	}
	if !unindexed {
		q.where(cond)
	}
	if err := hitFilters(q, f); err != nil {
		return nil, err
	}
	col := grep.NewCollector(plan.Re, gq)
	checked := 0
	var verifiedBytes int64
	narrows, broad := grepNarrows(f), false
	metadataStream := false
	b := budget(ctx)
	deadline := time.Now().Add(b)
	direction := "newest first"
	if gq.Sort == format.SortOldest {
		direction = "oldest first"
	}
	startupStage := "acquiring the read transaction and setting its timeout"
	// A cursor lets the scan stop without draining the rest of the
	// candidates; each fetch gets what is left of the budget.
	// The candidate cursor and page hydration must observe one snapshot,
	// even when another request edits, hides, redacts or deletes a
	// candidate between these statements.
	err = s.readTransaction(ctx, b, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		var narrowedConversations []string
		if narrows {
			startupStage = "resolving filtered sessions"
			// The filtered conversations first, so the candidate query
			// reads their messages and not every trigram match
			// (grepConvCap).
			ids, ok, err := grepConversations(ctx, tx, f)
			if err != nil {
				return err
			}
			if ok && len(ids) == 0 {
				return nil // no conversation passes the filters: nothing to scan
			}
			if ok {
				narrowedConversations = ids
				q.inConversations(ids)
			}
			broad = !ok
			if unindexed && !ok {
				return fmt.Errorf("%w: the selected session tree exceeds %d conversations; narrow the session or use an indexable pattern", ErrBadRequest, grepConvCap)
			}
		}
		candidateSQL := grepCandidates(q, gq.Sort == format.SortOldest)
		candidateArgs := q.args
		if unindexed {
			candidateSQL = grepCandidatesLimit(q, gq.Sort == format.SortOldest, grepSessionScanRows+1)
		}
		// A successful conversation narrowing gives metadata selection an
		// indexed entry point. Without it, even a metadata-only scan may
		// visit the entire corpus before applying kind/time filters. A kind
		// and time range has its own index.
		if !unindexed && (len(narrowedConversations) > 0 && grepMetadataUseful(f) || grepRangeEligible(f)) {
			startupStage = "planning text candidates"
			left := time.Until(deadline)
			if left <= 0 {
				return context.DeadlineExceeded
			}
			if err := setTimeout(ctx, tx, left); err != nil {
				return err
			}
			if err := grepSettings(ctx, tx, f); err != nil {
				return err
			}
			choice, intersect, err := grepPlanChoice(ctx, tx, q, f, gq.Sort == format.SortOldest, deadline)
			if err != nil {
				return err
			}
			oldest := gq.Sort == format.SortOldest
			// intersects reports whether it set the candidates.
			intersects := func() (bool, error) {
				startupStage = "planning text candidates"
				re := plan.Re
				if gq.Fixed {
					re = nil
				}
				iq, err := grepIntersected(ctx, tx, q, re, oldest, deadline)
				if err != nil || iq == nil {
					return false, err
				}
				candidateSQL, candidateArgs = grepCandidates(iq, oldest), iq.args
				return true, nil
			}
			chosen := false
			if intersect == grepIntersectsFirst {
				if chosen, err = intersects(); err != nil {
					return err
				}
			}
			streams := false
			switch {
			case chosen:
			case choice == grepReadsRange:
				candidateSQL = grepRangeCandidates(q, f, narrowedConversations, oldest, maxCandidates)
				candidateArgs = q.args
				chosen = true
			case choice == grepProbesMetadata && len(narrowedConversations) > 0:
				startupStage = "resolving filtered messages"
				left = time.Until(deadline)
				if left <= 0 {
					return context.DeadlineExceeded
				}
				if err := setTimeout(ctx, tx, left); err != nil {
					return err
				}
				ids, complete, err := grepMetadataCandidates(ctx, tx, f, narrowedConversations)
				if err != nil {
					return err
				}
				if complete {
					if len(ids) == 0 {
						return nil
					}
					candidateSQL = grepFilteredCandidates(q, ids, oldest)
					candidateArgs = q.args
					chosen = true
				}
				streams = !complete && grepMetadataStreamEligible(plan.Re)
			}
			if !chosen && intersect == grepIntersectsLast {
				if chosen, err = intersects(); err != nil {
					return err
				}
			}
			if !chosen && streams {
				metadataStream = true
				candidateSQL, candidateArgs, err = grepMetadataStreamQuery(f, narrowedConversations, oldest, maxCandidates)
				if err != nil {
					return err
				}
			}
		}
		startupStage = "declaring the candidate cursor"
		left := time.Until(deadline)
		if left <= 0 {
			return context.DeadlineExceeded
		}
		if err := setTimeout(ctx, tx, left); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DECLARE grep_candidates NO SCROLL CURSOR FOR `+candidateSQL, candidateArgs...); err != nil {
			return err
		}
		startupStage = "fetching the first candidate page"
		for {
			left := time.Until(deadline)
			if left <= 0 {
				return context.DeadlineExceeded
			}
			if err := setTimeout(ctx, tx, left); err != nil {
				return err
			}
			rows, err := tx.Query(ctx, `FETCH 256 FROM grep_candidates`)
			if err != nil {
				return err
			}
			ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
			if err != nil {
				return err
			}
			if len(ids) == 0 {
				break
			}
			startupStage = "loading candidate bodies and metadata"
			left = time.Until(deadline)
			if left <= 0 {
				return context.DeadlineExceeded
			}
			if err := setTimeout(ctx, tx, left); err != nil {
				return err
			}
			if metadataStream {
				sizes, sizeErr := tx.Query(ctx, grepCandidateSizes, ids)
				if sizeErr != nil {
					return sizeErr
				}
				lengths, sizeErr := pgx.CollectRows(sizes, pgx.RowTo[int64])
				if sizeErr != nil {
					return sizeErr
				}
				for i, length := range lengths {
					if length > grepContinuationBody {
						ids = ids[:i]
						page.Truncated = true
						page.Reason = fmt.Sprintf("metadata scan candidate exceeds the %d-byte body limit; narrow the search", grepContinuationBody)
						break
					}
				}
				if len(ids) == 0 {
					break
				}
				left = time.Until(deadline)
				if left <= 0 {
					return context.DeadlineExceeded
				}
				if err := setTimeout(ctx, tx, left); err != nil {
					return err
				}
			}
			if unindexed {
				// Use actual stored byte lengths, not ingestion's text_len, and
				// exclude oversized bodies before sending them to the client.
				rows, err = tx.Query(ctx, grepCandidateSizes, ids)
				if err != nil {
					return err
				}
				sizes, err := pgx.CollectRows(rows, pgx.RowTo[int64])
				if err != nil {
					return err
				}
				allowed, bytes := 0, verifiedBytes
				for _, size := range sizes {
					if checked+allowed >= grepSessionScanRows || bytes+size > grepSessionScanBytes {
						page.Truncated = true
						page.Reason = fmt.Sprintf("unindexed session scan reached its %d-message or %d-byte verification limit; narrow the filters or use an indexable pattern", grepSessionScanRows, grepSessionScanBytes)
						break
					}
					allowed++
					bytes += size
				}
				ids = ids[:allowed]
				if len(ids) == 0 {
					break
				}
				left = time.Until(deadline)
				if left <= 0 {
					return context.DeadlineExceeded
				}
				if err := setTimeout(ctx, tx, left); err != nil {
					return err
				}
			}
			rows, err = tx.Query(ctx, grepCandidateBodies, ids)
			if err != nil {
				return err
			}
			got, more := 0, true
			for rows.Next() {
				if metadataStream && (ctx.Err() != nil || time.Until(deadline) <= 0) {
					rows.Close()
					if ctx.Err() != nil {
						return ctx.Err()
					}
					return context.DeadlineExceeded
				}
				var sha []byte
				var body string
				h, err := scanHit(rows, &sha, &body)
				if err != nil {
					rows.Close()
					return err
				}
				got++

				verifiedBytes += int64(len(body))
				checked++
				r := grep.Row{Session: h.SessionID, Text: body, Ref: h}
				copy(r.SHA[:], sha)
				if !col.Add(r) {
					more = false
					break
				}
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
			if !more || got == 0 || page.Truncated {
				break
			}
			startupStage = "fetching candidate IDs"
		}
		if checked >= maxCandidates {
			page.Truncated = true
			page.Reason = fmt.Sprintf("stopped after verifying %d candidates, %s; narrow the pattern or the filters", checked, direction)
		}
		return nil
	})
	if timedOut(err) {
		page.Truncated = true
		if checked == 0 {
			page.Reason = grepStartupTimeoutReason(b, gq.Timeout, startupStage)
		} else {
			page.Reason = fmt.Sprintf("timed out after %s: checked %d candidates, %s; narrow with --agent, --repo, --kind or --since, or a longer literal", b.Round(time.Second), checked, direction)
		}
		if broad {
			page.Notes = append(page.Notes, fmt.Sprintf("the filters admit more than %d conversations, so the scan was not narrowed to them first", grepConvCap))
		}
	} else if err != nil {
		return nil, err
	}
	if metadataStream && page.Truncated {
		page.Notes = append(page.Notes, "hit-offset pagination does not resume an incomplete metadata scan; narrow the filters or use continuation to search the remaining messages")
	}
	if unindexed && page.Truncated {
		page.Notes = append(page.Notes, "hit-offset pagination does not resume an incomplete session scan; narrow the filters to search the remaining messages")
	}
	if gq.Sort == format.SortRelevance && page.Truncated {
		page.Notes = append(page.Notes, "ranked by matches per message among the messages checked")
	}
	ctx, done := followUp(ctx)
	defer done()
	res := col.Result()
	page.Total, page.TotalSessions, page.Next = res.Total, res.TotalSessions, res.Next
	page.Exact = !res.Capped && !page.Truncated
	var sessions []string
	for _, fh := range res.Hits {
		h := fh.Ref.(format.Hit)
		h.Lines, h.MoreLines, h.Copies = fh.Lines, fh.MoreLines, fh.Copies
		page.Hits = append(page.Hits, h)
		sessions = append(sessions, h.SessionID)
	}
	if page.SessionInfo, err = s.hitSessions(ctx, page.Hits); err != nil {
		return nil, err
	}
	var convIDs []string
	for _, sh := range res.Sessions {
		convIDs = append(convIDs, sh.Ref.(format.Hit).ConversationID)
	}
	infos, err := s.conversations(ctx, convIDs)
	if err != nil {
		return nil, err
	}
	for _, sh := range res.Sessions {
		info := infos[sh.Ref.(format.Hit).ConversationID]
		info.Hits = sh.Hits
		page.Sessions = append(page.Sessions, info)
	}
	short, err := s.addresses(ctx, sessions)
	if err != nil {
		return nil, err
	}
	for i := range page.Hits {
		page.Hits[i].Address = format.MessageAddress(short[page.Hits[i].SessionID], page.Hits[i].Ordinal)
	}
	return page, nil
}

// oldestFirst orders candidates by time, oldest first. Adding nothing to ts
// keeps the planner from reading a single kind in the order of
// messages_live_kind_ts_idx: it would walk all history for a pattern that
// only recent messages match.
const oldestFirst = `m.ts+interval '0' NULLS LAST,m.id`

// grepCandidates selects the messages q's trigram conditions and filters
// admit, by time, at most maxCandidates.
//
// There is deliberately no messages(ts) index for this order. The
// trigram bitmap scan reads only the candidates and sorts them; with a ts
// index the planner (planning a cursor for its first rows) may instead
// walk every message newest first, filtering each by the pattern. That
// wins when matches are common and recent, but when they are few and old
// it reads nearly the whole table: in a 100,000-message corpus whose 3%
// matches sit in the oldest sessions it touched 97,000 rows against
// 3,100 without the index. Grep's cost stays bounded by its candidates
// instead (TestGrepOldMatchesScalingConstant).
func grepCandidates(q *query, oldest bool) string {
	return grepCandidatesLimit(q, oldest, maxCandidates)
}

func grepCandidatesLimit(q *query, oldest bool, limit int) string {
	order := ` ORDER BY m.ts DESC NULLS LAST, m.id LIMIT `
	if oldest {
		order = ` ORDER BY ` + oldestFirst + ` LIMIT `
	}
	return `SELECT m.id FROM ` + q.source() + ` WHERE ` + q.sql() + order + strconv.Itoa(limit)
}

// Only one cursor page is hydrated. WITH ORDINALITY retains its exact order,
// including timestamp ties, undated rows, and the oldest-first direction.
const grepCandidateBodies = `SELECT ` + hitCols + `,m.content_sha,m.text
 FROM unnest($1::uuid[]) WITH ORDINALITY page(id,n) JOIN ` + from + ` ON page.id=m.id ORDER BY page.n`

// Length inspection preserves cursor order and runs in the same snapshot as
// body hydration. octet_length is accurate even when text_len is stale.
const grepCandidateSizes = `SELECT octet_length(m.text)::bigint
 FROM unnest($1::uuid[]) WITH ORDINALITY page(id,n) JOIN messages m ON page.id=m.id ORDER BY page.n`

// grepConvCap bounds the conversations grep resolves before its scan
// when a filter names them (grepConversations). Under it, the candidate
// query ANDs messages_conversation_ordinal_idx with the trigram index
// and reads only those conversations' messages, so a repo that holds a
// small share of a large corpus costs its share and not the whole
// trigram bitmap (a broad pattern over 2.2M messages took 35 s before
// its first row: notes/log/perf/shared-stack-2026-10-03.md). Over it, the
// filter is broad, the list itself is work, and the trigram bitmap alone
// is the better plan, so the query keeps its shape.
const grepConvCap = 5000

// grepNarrows reports whether f has a filter on conversations that
// grepConversations resolves first: agent, repo, device, user, session,
// subagents, branch or since.
func grepNarrows(f format.Filters) bool {
	q := &query{}
	grepConvWhere(q, f)
	return len(q.conds) > 0
}

// grepConvWhere adds f's conditions on conversations, as sessionsPage
// has them, over listed c with devices d and users u joined (convWhere,
// the session tree, since, and convFilters, whose live-session
// conditions read as true for a conversation whose device is missing).
// since bounds the last activity, which ingest keeps at or above every
// message's ts (refreshDigest), so a conversation whose last activity
// precedes since holds no message at or after it. No IS NULL arm: last
// activity is NULL only when the harness gave none and no message has a
// ts (old Codex rollouts without timestamps), and the candidate query's
// m.ts>=since admits none of those rows either. The message predicates
// (m.ts among them) stay in the candidate query, so the hits are the
// same with or without this step.
func grepConvWhere(q *query, f format.Filters) {
	convWhere(q, f)
	if f.Session != "" {
		q.where(sessionTree(q, f.Session))
		if f.Self {
			q.where("c.user_id=" + q.arg(f.Owner) + "::uuid")
		}
	}
	if !f.Since.IsZero() {
		q.where("c.last_activity_at>=" + q.arg(f.Since))
	}
	convFilters(q, f)
}

// grepConvQuery selects the ids of the visible conversations q admits,
// at most limit. Their order has no result semantics: the caller uses
// every id through grepConvCap and discards the list above it. The
// candidate query still orders the final matches by message time.
func grepConvQuery(q *query, limit int) string {
	return `SELECT c.id::text FROM ` + listed + ` c LEFT JOIN devices d ON d.id=c.device_id LEFT JOIN users u ON u.id=c.user_id WHERE ` + q.sql() +
		` LIMIT ` + strconv.Itoa(limit)
}

// grepConversations resolves the conversations f's conversation filters
// admit (grepConvWhere; the caller checks grepNarrows), for the candidate
// query to read only their messages. It returns false when they admit
// more than grepConvCap conversations: the scan then keeps its shape.
// The query runs in grep's transaction, under its statement timeout.
func grepConversations(ctx context.Context, tx pgx.Tx, f format.Filters) ([]string, bool, error) {
	q := &query{}
	grepConvWhere(q, f)
	rows, err := tx.Query(ctx, grepConvQuery(q, grepConvCap+1), q.args...)
	if err != nil {
		return nil, false, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, false, err
	}
	if len(ids) > grepConvCap {
		return nil, false, nil
	}
	return ids, true, nil
}

// Search ranks lexical matches by ts_rank_cd. Auto relaxation retains
// phrases and a filtered, index-evidenced rarest matching term. Planning
// and ranking share one deadline and a strategy independent of offset.
func (s *Store) Search(ctx context.Context, sq format.SearchQuery, f format.Filters) (*format.Page, error) {
	if _, err := format.SearchMatching(sq.Matching); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadRequest, err)
	}
	if strings.TrimSpace(sq.Query) == "" {
		return nil, fmt.Errorf("%w: query is empty", ErrBadRequest)
	}
	if err := s.resolveFilterSession(ctx, &f); err != nil {
		return nil, err
	}
	if err := s.resolveFilterRepo(ctx, &f); err != nil {
		return nil, err
	}
	n := pageLimit(sq.Limit)
	page := &format.Page{Hits: []format.Hit{}, Offset: sq.Offset}
	b := budget(ctx)
	sort, err := format.SortFor("search", f.Sort)
	if err != nil {
		return nil, err
	}
	f.Sort = sort
	searchCtx, cancel := context.WithTimeout(ctx, b)
	defer cancel()
	var match format.SearchMatch
	var hits []format.Hit
	var more, capped bool
	conversations, err := s.searchConversations(searchCtx, searchDeadline(searchCtx), f)
	if err == nil {
		match, err = format.PlanSearch(searchCtx, sq.Query, sq.Matching, s.searchProbe(searchDeadline(searchCtx), f, conversations))
	}
	if err == nil {
		hits, more, capped, err = s.rank(searchCtx, time.Until(searchDeadline(searchCtx)), match, sq.Offset, n, f, conversations)
	}
	if err == nil && match.Note != "" {
		page.Notes = append(page.Notes, match.Note)
	}
	if err == nil && capped {
		page.Notes = append(page.Notes, fmt.Sprintf("ranked only the newest %s matches; older and undated ones are left out — add terms or filters", format.Thousands(searchRankCap)))
	}
	if timedOut(err) {
		page.Truncated = true
		page.Reason = fmt.Sprintf("timed out after %s before lexical matching probes or ranking finished; narrow with --agent, --repo, --kind or --since, or more specific terms", b.Round(time.Second))
		return page, nil
	}
	if err != nil {
		return nil, err
	}
	page.Hits = hits
	if more {
		page.Next = sq.Offset + len(hits)
	}
	ctx, done := followUp(ctx)
	defer done()
	var sessions []string
	for _, h := range hits {
		sessions = append(sessions, h.SessionID)
	}
	short, err := s.addresses(ctx, sessions)
	if err != nil {
		return nil, err
	}
	for i := range page.Hits {
		page.Hits[i].Address = format.MessageAddress(short[page.Hits[i].SessionID], page.Hits[i].Ordinal)
	}
	if page.SessionInfo, err = s.hitSessions(ctx, page.Hits); err != nil {
		return nil, err
	}
	return page, nil
}

// searchDeadline is set once for probes and ranking, never per retry.
func searchDeadline(ctx context.Context) time.Time { d, _ := ctx.Deadline(); return d }

func searchConditions(q *query, match format.SearchMatch) string {
	tsq := q.arg(match.WebQuery())
	q.where("m.tsv @@ websearch_to_tsquery('simple'," + tsq + ")")
	if match.Any {
		for _, phrase := range match.Phrases {
			q.where("m.tsv @@ phraseto_tsquery('simple'," + q.arg(phrase) + ")")
		}
	}
	return tsq
}

// hitSessions describes the sessions of hits, in order of first hit.
func (s *Store) hitSessions(ctx context.Context, hits []format.Hit) ([]format.ConversationInfo, error) {
	var ids []string
	for _, h := range hits {
		if !slices.Contains(ids, h.ConversationID) {
			ids = append(ids, h.ConversationID)
		}
	}
	infos, err := s.conversations(ctx, ids)
	if err != nil {
		return nil, err
	}
	var out []format.ConversationInfo
	for _, id := range ids {
		out = append(out, infos[id])
	}
	return out, nil
}

// conversationBoost weighs the rank of prompts and replies (user,
// assistant, agent_message) against tool calls and their output, so a
// conversation turn outranks a log dump that matches as well.
const conversationBoost = 1.5

// searchRankCap is how many matches a search by relevance ranks, the newest.
// Ranking a message loads its word vector, which mostly lies outside the
// table: one read each, up to 1 ms from disk, and a common word can match
// hundreds of thousands in two weeks. The local index, which ranks without
// such reads, allows more. Tests lower it.
var searchRankCap = 5000

// rankSettings prepares the transaction for ranking, as boundedSettings does
// for the probes, with the memory grep takes: a bitmap that forgets rows loads
// the word vector of every message on a page to check it again.
func rankSettings(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, raiseWorkMem+`,set_config('enable_seqscan','off',true),set_config('max_parallel_workers_per_gather','0',true)`, grepWorkMem)
	return err
}

// rank returns hits offset..offset+n of a websearch query, identical texts
// collapsed (copies counted among the rows read), whether more follow, and
// whether matches older than the newest searchRankCap were left out.
func (s *Store) rank(ctx context.Context, b time.Duration, match format.SearchMatch, offset, n int, f format.Filters, conversations []string) ([]format.Hit, bool, bool, error) {
	q := &query{}
	tsq := searchConditions(q, match)
	if err := searchFilters(q, f, conversations); err != nil {
		return nil, false, false, err
	}
	terms := queryTerms(match.WebQuery())
	// Read enough rows to fill the page after collapsing copies.
	window := min((offset+n)*3+16, 3000)
	var out []format.Hit
	more, capped := false, false
	// Order the matches by time and rank only those kept: the newest
	// searchRankCap, or the page itself when time is the order asked for. One
	// more tells whether any were left out. The index alone finds the matches
	// of words; a phrase, or a word such as claude-code that parses to one,
	// loads the vector of every candidate to check positions.
	newest := ` ORDER BY m.ts DESC NULLS LAST, m.id LIMIT `
	kept, keep := newest, searchRankCap
	order := ` ORDER BY score DESC, m.ts DESC NULLS LAST, m.id LIMIT `
	switch f.Sort {
	case format.SortNewest:
		order, keep = newest, window+1
	case format.SortOldest:
		order = ` ORDER BY ` + oldestFirst + ` LIMIT `
		kept, keep = order, window+1
	}
	err := s.read(ctx, b, func(tx pgx.Tx) error {
		if err := rankSettings(ctx, tx); err != nil {
			return err
		}
		// Prompts and replies outrank tool calls and output that match as
		// well (the local index weighs bm25 the same way).
		// Only the page's rows load their text and attribution: a common word
		// matches far more messages than a page holds.
		rows, err := tx.Query(ctx, `WITH matched AS MATERIALIZED (SELECT m.id,m.ts FROM `+q.source()+` WHERE `+q.sql()+kept+strconv.Itoa(keep+1)+`)
			SELECT `+hitCols+`,ranked.score,m.content_sha,left(m.text,65536),(SELECT count(*) FROM matched)>`+strconv.Itoa(keep)+`
			FROM `+messagesFirst+` JOIN (SELECT m.id,ts_rank_cd(m.tsv,websearch_to_tsquery('simple',`+tsq+`))
			* CASE WHEN m.kind IN ('user','assistant','agent_message') THEN `+strconv.FormatFloat(conversationBoost, 'f', -1, 64)+` ELSE 1 END AS score
			FROM (SELECT m.id FROM matched m`+kept+strconv.Itoa(keep)+`) kept
			JOIN LATERAL (SELECT * FROM messages WHERE id=kept.id OFFSET 0) m ON true`+order+strconv.Itoa(window+1)+`) ranked ON ranked.id=m.id`+order+strconv.Itoa(window+1), q.args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		at := map[string]int{} // content hash -> index in out, or -1 before the page
		groups := 0
		read := 0
		for rows.Next() {
			read++
			var score float32
			var sha []byte
			var body string
			h, err := scanHit(rows, &score, &sha, &body, &capped)
			if err != nil {
				return err
			}
			if read > window {
				more = true
				break
			}
			if i, dup := at[string(sha)]; dup {
				if i >= 0 {
					out[i].Copies++
				}
				continue
			}
			groups++
			if groups <= offset {
				at[string(sha)] = -1
				continue
			}
			if len(out) == n {
				more = true
				at[string(sha)] = -1
				continue
			}
			h.Score = float64(score)
			h.Snippet, h.TextLine = snippet(body, terms)
			at[string(sha)] = len(out)
			out = append(out, h)
		}
		return rows.Err()
	})
	return out, more, capped && f.Sort != format.SortNewest && f.Sort != format.SortOldest, err
}

// Sessions lists conversations by last activity, newest first: those
// matching glob (session id, title, repo or cwd; see format.GlobLike) and
// the filters (agent, repo, device, user, subagents, the excluded session;
// since and until apply to the last activity). One page of f.Limit after
// cursor (format.SessionCursor; from the start when empty).
func (s *Store) Sessions(ctx context.Context, glob, cursor string, f format.Filters) (out *format.Sessions, err error) {
	err = s.budgeted(ctx, func(s *Store) error {
		out, err = s.sessions(ctx, glob, cursor, f)
		return err
	})
	return out, err
}

func (s *Store) sessions(ctx context.Context, glob, cursor string, f format.Filters) (*format.Sessions, error) {
	sort, err := format.SortFor("sessions", f.Sort)
	if err != nil {
		return nil, err
	}
	if err := s.resolveFilterRepo(ctx, &f); err != nil {
		return nil, err
	}
	var after *format.SessionKey
	if cursor != "" {
		k, err := format.ParseSessionCursor(cursor)
		if err != nil {
			return nil, err
		}
		if _, err := uuid.Parse(k.ID); err != nil {
			return nil, fmt.Errorf("%w: cursor %q: not a sessions cursor", ErrBadRequest, cursor)
		}
		after = &k
	}
	n := pageLimit(f.Limit)
	sql, args := sessionsPage(glob, f, sort == format.SortOldest, after, n+1)
	rows, err := s.db().Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	out := &format.Sessions{}
	if out.Sessions, err = collect(rows, scanConv); err != nil {
		return nil, err
	}
	if len(out.Sessions) > n {
		out.Sessions, out.HasMore = out.Sessions[:n], true
		out.Next = format.SessionCursor(out.Sessions[n-1])
	}
	if out.Sessions == nil {
		out.Sessions = []format.ConversationInfo{}
	}
	if err := s.shortenConvs(ctx, out.Sessions); err != nil {
		return nil, err
	}
	return out, nil
}

// sessionsPage is the query for limit sessions after the cursor key
// after (nil: from the start), in order of last activity, undated
// sessions last, ties by id. The keyset walks
// conversation_activity_idx, which holds visible conversations only
// (joining each entry to its conversation): dated sessions after the key, then undated
// ones, each branch stopping at limit, so a page reads at most 2·limit rows
// however many sessions there are (unless a filter rejects most of
// them). Devices and users join inside the page only when a filter needs
// them (the planner drops an unused left join), and the output columns
// join to the page's rows only.
func sessionsPage(glob string, f format.Filters, oldest bool, after *format.SessionKey, limit int) (string, []any) {
	q := &query{}
	convWhere(q, f)
	if f.ExcludeSession != "" {
		q.where(excludeSessionTree(q, f.ExcludeSession))
	}
	if !f.Since.IsZero() {
		q.where("c.last_activity_at>=" + q.arg(f.Since))
	}
	if !f.Until.IsZero() {
		q.where("c.last_activity_at<" + q.arg(f.Until))
	}
	convFilters(q, f)
	if like := format.GlobLike(glob); like != "" {
		a := q.arg(like)
		q.where(fmt.Sprintf("(c.session_id ILIKE %[1]s OR COALESCE(c.title,'') ILIKE %[1]s OR COALESCE(c.repo_root,c.cwd,'') ILIKE %[1]s OR COALESCE(c.repo_root,c.cwd,'') ILIKE '%%/' || %[1]s)", a))
	}
	page := `SELECT c.* FROM ` + listed + ` c LEFT JOIN devices d ON d.id=c.device_id LEFT JOIN users u ON u.id=c.user_id WHERE ` + q.sql()
	cmp, dir := "<", " DESC"
	if oldest {
		cmp, dir = ">", ""
	}
	lim := " LIMIT " + strconv.Itoa(limit)
	var parts []string
	undated := page + ` AND c.last_activity_at IS NULL`
	if after != nil && after.Undated {
		undated += ` AND c.aid` + cmp + q.arg(after.ID) + `::uuid`
	} else {
		dated := page + ` AND c.last_activity_at IS NOT NULL`
		if after != nil {
			dated += ` AND (c.last_activity_at,c.aid)` + cmp + `(` + q.arg(after.Time()) + `::timestamptz,` + q.arg(after.ID) + `::uuid)`
		}
		parts = append(parts, `(`+dated+` ORDER BY c.last_activity_at`+dir+`,c.aid`+dir+lim+`)`)
	}
	parts = append(parts, `(`+undated+` ORDER BY c.last_activity_at`+dir+`,c.aid`+dir+lim+`)`)
	// The branches are ordered explicitly before the page's LIMIT: Append
	// happens to emit them in order, but nothing promises that (a Parallel
	// Append need not), and the LIMIT would then drop dated rows. The sort
	// is over at most two branches of limit rows each.
	return `SELECT ` + convCols + ` FROM (SELECT * FROM (` + strings.Join(parts, ` UNION ALL `) + `) p ORDER BY p.last_activity_at` + dir + ` NULLS LAST,p.id` + dir + lim + `) c` + convJoins +
		` ORDER BY c.last_activity_at` + dir + ` NULLS LAST,c.id` + dir, q.args
}

// conversations loads conversation infos by id, addresses shortened.
func (s *Store) conversations(ctx context.Context, ids []string) (map[string]format.ConversationInfo, error) {
	out := map[string]format.ConversationInfo{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.db().Query(ctx, `SELECT `+convCols+` FROM `+convFrom+` WHERE c.id=ANY($1::uuid[])`, ids)
	if err != nil {
		return nil, err
	}
	list, err := collect(rows, scanConv)
	if err != nil {
		return nil, err
	}
	if err := s.shortenConvs(ctx, list); err != nil {
		return nil, err
	}
	for _, c := range list {
		out[c.ID] = c
	}
	return out, nil
}

// shortenConvs sets each conversation's address and its parent's.
func (s *Store) shortenConvs(ctx context.Context, cs []format.ConversationInfo) error {
	var ids []string
	for _, c := range cs {
		ids = append(ids, c.SessionID, c.ParentSession)
	}
	short, err := s.addresses(ctx, ids)
	if err != nil {
		return err
	}
	for i := range cs {
		cs[i].Address, cs[i].ParentSession = short[cs[i].SessionID], short[cs[i].ParentSession]
	}
	return nil
}

// addressConversations includes hidden sessions only for their owner or an
// administrator performing a mutation. An empty owner and false admin retain
// the ordinary visible-only read scope.
const addressConversations = `(SELECT * FROM conversations WHERE hidden_at IS NULL OR user_id=NULLIF($1,'')::uuid OR $2)`

// sessionsWithPrefix returns up to limit distinct visible session ids starting
// with prefix.
func (s *Store) sessionsWithPrefix(ctx context.Context, prefix string, limit int) ([]string, error) {
	return s.addressSessionsWithPrefix(ctx, prefix, limit, "", false)
}

func (s *Store) addressSessionsWithPrefix(ctx context.Context, prefix string, limit int, owner string, admin bool) ([]string, error) {
	rows, err := s.db().Query(ctx, `SELECT DISTINCT session_id COLLATE "C" FROM `+addressConversations+` c WHERE session_id COLLATE "C" LIKE $3 ORDER BY 1 LIMIT $4`, owner, admin, likeEscape(prefix)+"%", limit)
	if err != nil {
		return nil, err
	}
	return collect(rows, func(r pgx.Row) (string, error) {
		var id string
		return id, r.Scan(&id)
	})
}

// addresses maps session ids to their shortest unique prefixes: each id
// against the ids just before and after it in byte order.
func (s *Store) addresses(ctx context.Context, ids []string) (map[string]string, error) {
	out := map[string]string{}
	for _, id := range ids {
		if _, done := out[id]; done || id == "" {
			continue
		}
		var nb []string
		for _, q := range []string{
			`SELECT session_id FROM conversations WHERE hidden_at IS NULL AND session_id COLLATE "C" < $1 ORDER BY session_id COLLATE "C" DESC LIMIT 1`,
			`SELECT session_id FROM conversations WHERE hidden_at IS NULL AND session_id COLLATE "C" > $1 ORDER BY session_id COLLATE "C" LIMIT 1`,
		} {
			var x string
			err := s.db().QueryRow(ctx, q, id).Scan(&x)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return nil, err
			}
			nb = append(nb, x)
		}
		out[id] = format.ShortPrefix(id, nb)
	}
	return out, nil
}

// resolveFilterSession turns f.Session, a session id prefix, into the
// one session id it names.
func (s *Store) resolveFilterSession(ctx context.Context, f *format.Filters) error {
	if f.Session == "" {
		return nil
	}
	if f.Self { // the caller's own session: its exact id, never a prefix
		if f.Owner == "" {
			return fmt.Errorf("%w: session self needs the calling user", ErrBadRequest)
		}
		return nil
	}
	sid, err := s.resolveSession(ctx, f.Session)
	f.Session = sid
	return err
}

// resolveSession returns the one session id starting with prefix (an
// exact id wins over longer ones).
func (s *Store) resolveSession(ctx context.Context, prefix string) (string, error) {
	return s.resolveAddressSession(ctx, prefix, "", false)
}

func (s *Store) resolveAddressSession(ctx context.Context, prefix, owner string, admin bool) (string, error) {
	ids, err := s.addressSessionsWithPrefix(ctx, prefix, 6, owner, admin)
	if err != nil {
		return "", err
	}
	switch {
	case len(ids) == 0:
		return "", fmt.Errorf("%w: no session starts with %q", ErrNotFound, prefix)
	case len(ids) == 1 || ids[0] == prefix:
		return ids[0], nil
	}
	return "", format.AmbiguousError(prefix, ids)
}

// sessionAfter is how many messages read shows after the first when the
// address names a whole session.
const sessionAfter = 19

// locate finds the focus message of an address, the addressed line, and
// whether the address names a whole session. A path address prefers the
// caller's own device.
func (s *Store) locate(ctx context.Context, deviceID, address string) (string, int, bool, error) {
	return s.locateAddress(ctx, deviceID, address, "", false)
}

// locateAddress expands visibility only for explicitly authorized mutations.
func (s *Store) locateAddress(ctx context.Context, deviceID, address, owner string, admin bool) (string, int, bool, error) {
	a, err := format.ParseAddress(address)
	if err != nil {
		return "", 0, false, err
	}
	var id string
	one := func(sql string, args ...any) error {
		err := s.db().QueryRow(ctx, sql, append([]any{owner, admin}, args...)...).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	const best = ` ORDER BY m.superseded, m.on_active_path IS FALSE, m.version DESC, m.id LIMIT 1`
	switch a.Kind {
	case format.AddrMessage:
		sid, err := s.resolveAddressSession(ctx, a.Session, owner, admin)
		if err != nil {
			return "", 0, false, err
		}
		err = one(`SELECT m.id::text FROM messages m JOIN `+addressConversations+` c ON c.id=m.conversation_id WHERE c.session_id=$3 AND m.ordinal=$4`+best, sid, a.Ordinal)
		if errors.Is(err, ErrNotFound) {
			err = fmt.Errorf("%w: session %s has no message at ordinal %d", ErrNotFound, sid, a.Ordinal)
		}
		return id, a.Line, false, err
	case format.AddrPath:
		dev := deviceID
		if _, err := uuid.Parse(dev); err != nil {
			dev = uuid.Nil.String()
		}
		err = one(`SELECT m.id::text FROM messages m JOIN sources s ON s.id=m.source_id JOIN `+addressConversations+` c ON c.id=m.conversation_id WHERE s.path=$3 AND m.line_no=$4
			ORDER BY s.device_id=$5::uuid DESC, m.superseded, m.ordinal, m.id LIMIT 1`, a.Path, a.PathNo, dev)
		if errors.Is(err, ErrNotFound) {
			err = fmt.Errorf("%w: no indexed message at %s:%d", ErrNotFound, a.Path, a.PathNo)
		}
		return id, 0, false, err
	}
	if _, perr := uuid.Parse(a.Token); perr == nil {
		if err := one(`SELECT m.id::text FROM messages m JOIN `+addressConversations+` c ON c.id=m.conversation_id WHERE m.id=$3`, a.Token); err == nil {
			return id, 0, false, nil
		} else if !errors.Is(err, ErrNotFound) {
			return "", 0, false, err
		}
	}
	sid, err := s.resolveAddressSession(ctx, a.Token, owner, admin)
	if err != nil {
		return "", 0, false, err
	}
	err = one(firstLive(addressConversations+` c`, `c.session_id=$3`), sid)
	if errors.Is(err, ErrNotFound) {
		err = one(`SELECT m.id::text FROM messages m JOIN `+addressConversations+` c ON c.id=m.conversation_id WHERE c.session_id=$3
			ORDER BY m.superseded, m.on_active_path IS FALSE, c.depth, m.ordinal, m.id LIMIT 1`, sid)
	}
	if errors.Is(err, ErrNotFound) {
		err = fmt.Errorf("%w: session %s has no messages", ErrNotFound, sid)
	}
	return id, 0, true, err
}

// firstLive selects the first live row on the active path of the
// conversations convs (a FROM item aliased c) matching where: the
// shallowest conversation's lowest ordinal. Each conversation's first
// row comes from messages_default_filter_idx in ordinal order, so the
// session's length does not matter. A session with no such row needs
// the full order over all its rows (superseded, off the active path).
func firstLive(convs, where string) string {
	return `SELECT m.id::text FROM ` + convs + ` CROSS JOIN LATERAL (SELECT mm.id,mm.ordinal FROM messages mm
		WHERE mm.conversation_id=c.id AND NOT mm.superseded AND mm.on_active_path IS NOT FALSE ORDER BY mm.ordinal,mm.id LIMIT 1) m
		WHERE ` + where + ` ORDER BY c.depth,m.ordinal,m.id LIMIT 1`
}

// locateSelf finds the first message of the caller's own session: the
// exact session id, among owner's conversations only.
func (s *Store) locateSelf(ctx context.Context, owner, session string) (string, error) {
	if owner == "" {
		return "", fmt.Errorf("%w: read self needs the calling user", ErrBadRequest)
	}
	var id string
	err := s.db().QueryRow(ctx, firstLive(visible+` c`, `c.session_id=$1 AND c.user_id=$2`), session, owner).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = s.db().QueryRow(ctx, `SELECT m.id::text FROM messages m JOIN `+visible+` c ON c.id=m.conversation_id WHERE c.session_id=$1 AND c.user_id=$2
			ORDER BY m.superseded, m.on_active_path IS FALSE, c.depth, m.ordinal, m.id LIMIT 1`, session, owner).Scan(&id)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("%w: your session %s is not indexed yet", ErrNotFound, session)
	}
	return id, err
}

// Read returns the message an address names with its neighbours in
// conversation order (for a session address: its first messages), the
// focus text cut to the line offset and character budget, neighbours to a
// quarter of it. The filters' row view (superseded, branches) applies to
// the neighbours; the focus is always included.
func (s *Store) Read(ctx context.Context, deviceID string, rq format.ReadQuery, f format.Filters) (out *format.Context, err error) {
	err = s.budgeted(ctx, func(s *Store) error {
		out, err = s.readAt(ctx, deviceID, rq, f)
		return err
	})
	if err == nil && out != nil && s.RefreshSession != nil {
		s.RefreshSession(ctx, out.Conversation.ID)
	}
	return out, err
}

func (s *Store) readAt(ctx context.Context, deviceID string, rq format.ReadQuery, f format.Filters) (*format.Context, error) {
	var focus string
	var line int
	var session bool
	var err error
	if rq.Self {
		focus, err = s.locateSelf(ctx, f.Owner, rq.Address)
		session = true
	} else {
		focus, line, session, err = s.locate(ctx, deviceID, rq.Address)
	}
	if err != nil {
		return nil, err
	}
	before, after := rq.Before, rq.After
	if session && before == 0 && after == 0 {
		after = sessionAfter
	}
	if before < 0 || after < 0 || before > maxContext || after > maxContext {
		return nil, fmt.Errorf("%w: messages before and after must each be between 0 and %d", ErrBadRequest, maxContext)
	}
	var conv string
	var ord int64
	if err := s.db().QueryRow(ctx, `SELECT conversation_id::text,ordinal FROM messages WHERE id=$1`, focus).Scan(&conv, &ord); err != nil {
		return nil, err
	}
	if rq.Outline {
		return s.outline(ctx, conv, rq)
	}
	out := &format.Context{Focus: focus, Line: line}
	infos, err := s.conversations(ctx, []string{conv})
	if err != nil {
		return nil, err
	}
	out.Conversation = infos[conv]
	q := &query{}
	cid, o, id, fid := q.arg(conv), q.arg(ord), q.arg(focus), q.arg(focus)
	f.ExcludeConversation, f.ExcludeSession = "", ""
	f.Kinds, f.ExcludeKinds, f.Tools = nil, nil, nil
	if err := filters(q, f); err != nil {
		return nil, err
	}
	w := q.sql()
	sql := `SELECT * FROM (
		(SELECT ` + msgCols + ` FROM ` + from + ` WHERE m.conversation_id=` + cid + ` AND (m.ordinal,m.id::text)<(` + o + `,` + id + `::text) AND ` + w + ` ORDER BY m.ordinal DESC,m.id DESC LIMIT ` + strconv.Itoa(before+1) + `)
		UNION ALL (SELECT ` + msgCols + ` FROM ` + from + ` WHERE m.id=` + fid + `)
		UNION ALL (SELECT ` + msgCols + ` FROM ` + from + ` WHERE m.conversation_id=` + cid + ` AND (m.ordinal,m.id::text)>(` + o + `,` + id + `) AND ` + w + ` ORDER BY m.ordinal,m.id LIMIT ` + strconv.Itoa(after+1) + `)
	) x ORDER BY 3, 1`
	rows, err := s.db().Query(ctx, sql, q.args...)
	if err != nil {
		return nil, err
	}
	msgs, err := collect(rows, scanMessage)
	if err != nil {
		return nil, err
	}
	at := 0
	for i, m := range msgs {
		if m.ID == focus {
			at = i
		}
	}
	if at > before {
		msgs, at, out.MoreBefore = msgs[at-before:], before, true
	}
	if len(msgs)-at-1 > after {
		msgs, out.MoreAfter = msgs[:at+after+1], true
	}
	budget := rq.MaxChars
	if budget <= 0 {
		budget = format.DefaultMaxChars
	}
	short, err := s.addresses(ctx, []string{out.Conversation.SessionID})
	if err != nil {
		return nil, err
	}
	for i := range msgs {
		m := &msgs[i]
		m.Address = format.MessageAddress(short[m.Address], m.Ordinal)
		var e format.Excerpt
		if m.ID == focus {
			e = format.CutFocus(m.Text, rq.LineOffset, line, budget)
		} else {
			e = format.Cut(m.Text, 1, max(budget/4, 200))
		}
		m.Text, m.Lines, m.LineFrom, m.LineTo, m.Clipped = e.Text, e.Lines, e.From, e.To, e.Clipped
	}
	out.Messages = msgs
	return out, nil
}

// outline answers read --outline for a conversation: its user prompts and
// tool calls in order, failed calls flagged, spawned subagents named.
func (s *Store) outline(ctx context.Context, conv string, rq format.ReadQuery) (*format.Context, error) {
	infos, err := s.conversations(ctx, []string{conv})
	if err != nil {
		return nil, err
	}
	out := &format.Context{Conversation: infos[conv], Messages: []format.Message{}}
	out.Outline, out.OutlineNext, err = s.outlinePage(ctx, conv, out.Conversation.Repo, rq)
	out.OutlineMore = out.OutlineNext != ""
	return out, err
}

// outlinePage returns one page of a conversation's outline after
// rq.Cursor and the cursor of the next page ("" when none). It reads
// about a page of rows wherever the page falls: the keyset walks
// messages_default_filter_idx from the cursor's ordinal, and the failed
// calls and subagents are looked up for the page's rows only.
func (s *Store) outlinePage(ctx context.Context, conv, root string, rq format.ReadQuery) ([]format.OutlineEntry, string, error) {
	n, err := format.OutlinePage(rq)
	if err != nil {
		return nil, "", err
	}
	var after *outlineKey
	if rq.Cursor != "" {
		ord, id, err := format.ParseOutlineCursor(rq.Cursor)
		if err != nil {
			return nil, "", err
		}
		if _, err := uuid.Parse(id); err != nil {
			return nil, "", fmt.Errorf("%w: cursor %q: not an outline cursor", ErrBadRequest, rq.Cursor)
		}
		after = &outlineKey{ord, id}
	}
	type row struct {
		id, kind, tool, callID, text, sid string
		ord                               int64
		ts                                *time.Time
		isErr                             bool
	}
	sql, args := outlinePageQuery(conv, after, n+1)
	rows, err := s.db().Query(ctx, sql, args...)
	if err != nil {
		return nil, "", err
	}
	list, err := collect(rows, func(r pgx.Row) (row, error) {
		var x row
		return x, r.Scan(&x.id, &x.kind, &x.tool, &x.callID, &x.text, &x.sid, &x.ord, &x.ts, &x.isErr)
	})
	if err != nil {
		return nil, "", err
	}
	more := len(list) > n
	if more {
		list = list[:n]
	}
	var calls, msgIDs []string
	for _, x := range list {
		if x.callID != "" {
			calls = append(calls, x.callID)
		}
		msgIDs = append(msgIDs, x.id)
	}
	rows, err = s.db().Query(ctx, `SELECT DISTINCT tool_call_id FROM messages WHERE conversation_id=$1 AND NOT superseded AND is_error AND tool_call_id=ANY($2)`, conv, calls)
	if err != nil {
		return nil, "", err
	}
	failedList, err := collect(rows, func(r pgx.Row) (string, error) {
		var id string
		return id, r.Scan(&id)
	})
	if err != nil {
		return nil, "", err
	}
	rows, err = s.db().Query(ctx, `SELECT c.spawned_by_message_id::text,c.session_id FROM conversations c JOIN conversations p ON p.id=c.parent_conversation_id
		WHERE p.id=$1 AND c.spawned_by_message_id::text=ANY($2) AND c.hidden_at IS NULL
			AND (c.agent<>'antigravity' OR (p.agent=c.agent AND p.device_id=c.device_id AND p.hidden_at IS NULL AND p.id<>c.id))
		ORDER BY c.started_at,c.id`, conv, msgIDs)
	if err != nil {
		return nil, "", err
	}
	type kid struct{ msg, sid string }
	kids, err := collect(rows, func(r pgx.Row) (kid, error) {
		var k kid
		return k, r.Scan(&k.msg, &k.sid)
	})
	if err != nil {
		return nil, "", err
	}
	var sids []string
	for _, x := range list {
		sids = append(sids, x.sid)
	}
	for _, k := range kids {
		sids = append(sids, k.sid)
	}
	short, err := s.addresses(ctx, sids)
	if err != nil {
		return nil, "", err
	}
	out := []format.OutlineEntry{}
	for _, x := range list {
		e := format.NewOutlineEntry(format.MessageAddress(short[x.sid], x.ord), x.id, x.ord, x.ts, x.kind, x.tool, x.text, root)
		e.Error = x.isErr || x.callID != "" && slices.Contains(failedList, x.callID)
		for _, k := range kids {
			if k.msg == x.id {
				e.Subagents = append(e.Subagents, short[k.sid])
			}
		}
		out = append(out, e)
	}
	next := ""
	if more {
		next = format.OutlineCursor(out[len(out)-1])
	}
	return out, next, nil
}

// outlineKey is an outline entry's place in the outline's order.
type outlineKey struct {
	ordinal int64
	id      string
}

// outlinePageQuery selects limit outline rows of conversation conv after
// the key after (nil: from the start).
func outlinePageQuery(conv string, after *outlineKey, limit int) (string, []any) {
	q := &query{}
	q.where("m.conversation_id=" + q.arg(conv) + " AND NOT m.superseded AND m.on_active_path IS NOT FALSE AND m.kind IN ('user','tool_call')")
	if after != nil {
		// The ordinal bound is the index condition; ties on the ordinal
		// go on by id.
		o := q.arg(after.ordinal)
		q.where("m.ordinal>=" + o + " AND (m.ordinal>" + o + " OR m.id>" + q.arg(after.id) + "::uuid)")
	}
	return `SELECT m.id::text,m.kind,COALESCE(m.tool_name,''),COALESCE(m.tool_call_id,''),left(m.text,4000),c.session_id,m.ordinal,m.ts,COALESCE(m.is_error,false)
	FROM messages m JOIN conversations c ON c.id=m.conversation_id WHERE ` + q.sql() + ` ORDER BY m.ordinal,m.id LIMIT ` + strconv.Itoa(limit), q.args
}

// RawAt returns the transcript bytes of the message an address names, and
// whose evidence they are.
func (s *Store) RawAt(ctx context.Context, deviceID, address string) ([]byte, format.Attribution, error) {
	var a format.Attribution
	var offset, length int64
	err := s.budgeted(ctx, func(s *Store) error {
		focus, _, _, err := s.locate(ctx, deviceID, address)
		if err != nil {
			return err
		}
		var src string
		var gen int64
		var off, n *int64
		if err := s.db().QueryRow(ctx, `SELECT COALESCE(source_id::text,''),source_generation,byte_offset,byte_len FROM messages WHERE id=$1`, focus).Scan(&src, &gen, &off, &n); err != nil {
			return err
		}
		if src == "" || off == nil || n == nil || *n <= 0 {
			return fmt.Errorf("%w: message %s has no byte range; read shows its text", ErrBadRequest, focus)
		}
		offset, length = *off, *n
		a, err = s.attribution(ctx, src, gen, offset, length)
		return err
	})
	if err != nil {
		return nil, a, err
	}
	return s.fetch(ctx, a, offset, length)
}

func grepStartupTimeoutReason(b, requested time.Duration, stage string) string {
	raise := ""
	// The context budget has already lost preparation time. Also match the
	// displayed precision when only a caller deadline supplies the budget.
	if requested < MaxBudget && b.Round(time.Second) < MaxBudget {
		raise = fmt.Sprintf("raise the timeout (--timeout, or the timeout argument, up to %ds) or ", int(MaxBudget.Seconds()))
	}
	return fmt.Sprintf("timed out after %s while %s (checked 0 candidates); %snarrow with --agent, --repo, --kind or --since, or a longer literal", b.Round(time.Second), stage, raise)
}
