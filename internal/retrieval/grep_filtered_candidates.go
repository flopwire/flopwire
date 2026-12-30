package retrieval

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"regexp/syntax"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/flopwire/flopwire/internal/retrieval/format"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Metadata selection is an optimization, not a candidate cap. The extra row
// proves when the entire eligible set does not fit; then the original text
// index query runs without any message-ID restriction.
const grepMetadataCap = 20000

// The measured slow finite-OR query estimated 704 global text candidates,
// then rechecked large tool bodies before its metadata filter. Rare text
// predicates and plans already starting from metadata retain their access path.
// The gate changes only performance; estimates never restrict matching rows.
const grepTextCandidateFloor = 64

type grepCandidatePlan struct {
	Node     string              `json:"Node Type"`
	Relation string              `json:"Relation Name"`
	Index    string              `json:"Index Name"`
	Filter   string              `json:"Filter"`
	Rows     float64             `json:"Plan Rows"`
	Cost     float64             `json:"Total Cost"`
	Plans    []grepCandidatePlan `json:"Plans"`
}

func grepGlobalTextRows(p grepCandidatePlan) (float64, bool) {
	switch p.Node {
	case "Bitmap Index Scan":
		return p.Rows, p.Index == "messages_text_trgm_idx" || p.Index == "messages_tool_call_trgm_idx"
	case "BitmapOr":
		if len(p.Plans) == 0 {
			return 0, false
		}
		for _, child := range p.Plans {
			if _, ok := grepGlobalTextRows(child); !ok {
				return 0, false
			}
		}
		return p.Rows, true
	default:
		// In particular a BitmapAnd with conversation/metadata indexes already
		// narrows the heap recheck. Unknown shapes retain the original query.
		return 0, false
	}
}

func grepNeedsMetadataProbes(p grepCandidatePlan) bool {
	if p.Node == "Bitmap Heap Scan" && p.Relation == "messages" && p.Filter != "" && len(p.Plans) == 1 {
		if rows, ok := grepGlobalTextRows(p.Plans[0]); ok && rows > grepTextCandidateFloor {
			return true
		}
	}
	for _, child := range p.Plans {
		if grepNeedsMetadataProbes(child) {
			return true
		}
	}
	return false
}

// How grep selects candidates, read from the plan of the original query.
type grepChoice int

const (
	grepKeepsPlan      grepChoice = iota
	grepProbesMetadata            // the metadata cohort's primary keys (grepFilteredCandidates)
	grepReadsRange                // the kind and time range (grepRangeCandidates)
)

// grepRangeCost compares the two sides of a plan that intersects the text
// index with the kind and time index. The planner adds the text index to save
// heap visits, but it prices a pattern's text check like any cheap operator
// and a common pattern's trigram lists take seconds to intersect. dearer
// reports a text side that costs more than reading the range alone; rows is
// the range's estimated size and matches the text side's, 0 when the plan has
// no such intersection. A rare pattern's short lists cost less than the
// range, and keep the text index.
func grepRangeCost(p grepCandidatePlan) (rows, matches float64, dearer bool) {
	if p.Node == "BitmapAnd" {
		text, span := 0.0, -1.0
		for _, child := range p.Plans {
			if n, ok := grepGlobalTextRows(child); ok {
				text += child.Cost
				matches += n
			} else if child.Index == "messages_live_kind_ts_idx" {
				rows, span = child.Rows, child.Cost+child.Rows
			}
		}
		if span < 0 || text == 0 {
			return 0, 0, false
		}
		return rows, matches, text > span
	}
	for _, child := range p.Plans {
		if rows, matches, dearer = grepRangeCost(child); rows > 0 {
			return rows, matches, dearer
		}
	}
	return 0, 0, false
}

// grepIntersection is a condition that every message with a time meets. The
// planner cannot see that: it takes a time range whose bounds it does not
// know for a narrow one, and intersects the text index with
// messages_live_kind_ts_idx.
//
// Without it the planner may use the text index alone. For a pattern that its
// statistics do not hold it assumes one message in 10,000, and too few to
// make an intersection worthwhile. The index returns far more, from all
// history, and PostgreSQL checks each one's whole text before its time.
const grepIntersection = "m.ts BETWEEN (SELECT '-infinity'::timestamptz) AND (SELECT 'infinity'::timestamptz)"

// grepWorkMem holds an exact bitmap of a table of 8 GB. A bitmap over its
// memory forgets which rows of a page matched, and each row of the page has
// its text checked.
const grepWorkMem = "64MB"

// grepSettings gives the candidates of a grep that messages_live_kind_ts_idx
// can bound grepWorkMem, unless the server allows more. As in
// boundedSettings, no parallel workers share it; a cursor never has any.
func grepSettings(ctx context.Context, tx pgx.Tx, f format.Filters) error {
	if !grepRangeEligible(f) {
		return nil
	}
	_, err := tx.Exec(ctx, raiseWorkMem+`,set_config('max_parallel_workers_per_gather','0',true)`, grepWorkMem)
	return err
}

// grepTextAlone finds a plan that reads messages from the text index alone,
// although f's kinds and times have an index and the filters drop at least
// half of its messages. share is the part of the messages that the planner
// expects to pass the filters, 0 for any other plan.
func grepTextAlone(p grepCandidatePlan, f format.Filters) (share float64) {
	if !grepRangeEligible(f) {
		return 0
	}
	if p.Node == "Bitmap Heap Scan" && p.Relation == "messages" && len(p.Plans) == 1 {
		if text, ok := grepGlobalTextRows(p.Plans[0]); ok && 2*p.Rows <= text {
			return p.Rows / text
		}
		return 0
	}
	for _, child := range p.Plans {
		if share = grepTextAlone(child, f); share > 0 {
			return share
		}
	}
	return 0
}

// When to try grepIntersected.
type grepIntersect int

const (
	grepIntersectsNever grepIntersect = iota
	// Few messages pass the filters: looking them up by id costs less than
	// the two indexes, if they are as few as the planner expects.
	grepIntersectsLast
	// More pass than grepMetadataCap: listing them would take long and fail.
	grepIntersectsFirst
)

// grepRangeEligible reports filters that messages_live_kind_ts_idx can
// answer with a bounded read: its predicate, and a start time.
func grepRangeEligible(f format.Filters) bool {
	return !f.IncludeSuperseded && !f.IncludeBranches && !f.Since.IsZero()
}

// grepRangeCandidates is grepCandidates over the messages of f's kinds and
// times only. OFFSET 0 keeps q's text condition out of the inner scan, so it
// is checked on the range's rows and not looked up in the text index. q's
// complete conditions still apply: the inner ones only repeat some of them.
// No limit when limit is 0.
func grepRangeCandidates(q *query, f format.Filters, conversations []string, oldest bool, limit int) string {
	in := []string{"NOT superseded", "on_active_path IS NOT FALSE", "ts>=" + q.arg(f.Since)}
	if len(f.Kinds) > 0 {
		in = append(in, "kind=ANY("+q.arg(f.Kinds)+")")
	} else {
		in = append(in, searchedKinds)
	}
	if !f.Until.IsZero() {
		in = append(in, "ts<"+q.arg(f.Until))
	}
	if len(conversations) > 0 {
		in = append(in, "conversation_id=ANY("+q.arg(conversations)+"::uuid[])")
	}
	order := ` ORDER BY m.ts DESC NULLS LAST, m.id`
	if oldest {
		order = " ORDER BY " + oldestFirst
	}
	if limit > 0 {
		order += ` LIMIT ` + strconv.Itoa(limit)
	}
	return `SELECT m.id FROM (SELECT * FROM messages WHERE ` + strings.Join(in, " AND ") + ` OFFSET 0) m` +
		strings.TrimPrefix(messagesFirst, "messages m") + ` WHERE ` + q.sql() + order
}

// chooseGrep is grepChoiceFor; a test forces a choice that the planner makes
// only on a large table.
var chooseGrep = grepChoiceFor

func grepChoiceFor(p grepCandidatePlan, f format.Filters) grepChoice {
	rows, matches, dearer := grepRangeCost(p)
	switch {
	case dearer && rows <= grepMetadataCap && grepRangeEligible(f):
		return grepReadsRange
	case dearer || grepNeedsMetadataProbes(p):
		return grepProbesMetadata
	case rows > grepMetadataCap && matches > grepTextCandidateFloor:
		// The kind alone covers more than its filtered conversations may
		// hold, so intersecting it narrows a text list little.
		return grepProbesMetadata
	}
	return grepKeepsPlan
}

// Planning itself can be expensive on a large trigram index. A savepoint
// lets only our short statement timeout fall back without aborting the read
// snapshot. Other errors and caller cancellation remain errors.
var grepPlanningBudget = 100 * time.Millisecond // a test raises it

// grepPlanChoice reads the plan of q's candidates.
func grepPlanChoice(ctx context.Context, tx pgx.Tx, q *query, f format.Filters, oldest bool, deadline time.Time) (choice grepChoice, intersect grepIntersect, err error) {
	plan, ok, err := grepPlan(ctx, tx, q, oldest, deadline)
	if err != nil || !ok {
		return grepKeepsPlan, grepIntersectsNever, err
	}
	if share := grepTextAlone(plan, f); share > 0 {
		if intersect, err = grepIntersectionOrder(ctx, tx, share); err != nil {
			return grepKeepsPlan, grepIntersectsNever, err
		}
	}
	return chooseGrep(plan, f), intersect, nil
}

func grepIntersectionOrder(ctx context.Context, tx pgx.Tx, share float64) (grepIntersect, error) {
	var messages float64
	err := tx.QueryRow(ctx, `SELECT reltuples FROM pg_class WHERE oid='messages'::regclass`).Scan(&messages)
	if err == nil && share*messages > grepMetadataCap {
		return grepIntersectsFirst, nil
	}
	return grepIntersectsLast, err
}

// grepIntersected is q with grepIntersection, and nil when the planner does
// not intersect the indexes for it. On a small table the planner may prefer
// to read the range, which it now takes for a narrow one, without the text
// index.
//
// One folded literal (re) becomes a regexp: PostgreSQL checks a body against
// it in half the time of ILIKE. Its index lookup returns up to three times
// the messages, but the range drops most of them unread.
func grepIntersected(ctx context.Context, tx pgx.Tx, q *query, re *regexp.Regexp, oldest bool, deadline time.Time) (*query, error) {
	iq := &query{conds: append(slices.Clone(q.conds), grepIntersection), args: slices.Clone(q.args), bounded: q.bounded}
	if re != nil && iq.conds[0] == "m.text ILIKE $1" {
		if ast, err := syntax.Parse(re.String(), syntax.Perl); err == nil {
			if pattern, ok := foldedLiteralPattern(ast); ok {
				iq.conds[0], iq.args[0] = "m.text ~ $1", pattern
			}
		}
	}
	plan, ok, err := grepPlan(ctx, tx, iq, oldest, deadline)
	if err != nil || !ok {
		return nil, err
	}
	if rows, _, _ := grepRangeCost(plan); rows == 0 {
		return nil, nil
	}
	return iq, nil
}

// grepPlan is the plan of q's candidates; ok is false when planning took more
// than its budget.
func grepPlan(ctx context.Context, tx pgx.Tx, q *query, oldest bool, deadline time.Time) (plan grepCandidatePlan, ok bool, err error) {
	if _, err := tx.Exec(ctx, `SAVEPOINT grep_planning`); err != nil {
		return plan, false, err
	}
	left := time.Until(deadline)
	if left <= 0 {
		return plan, false, context.DeadlineExceeded
	}
	if err := setTimeout(ctx, tx, min(left, grepPlanningBudget)); err != nil {
		return plan, false, err
	}
	var raw []byte
	err = tx.QueryRow(ctx, `EXPLAIN (FORMAT JSON) `+grepCandidates(q, oldest), q.args...).Scan(&raw)
	if err != nil {
		var pgErr *pgconn.PgError
		if ctx.Err() != nil || time.Until(deadline) <= 0 || !errors.As(err, &pgErr) || pgErr.Code != "57014" || !strings.Contains(pgErr.Message, "statement timeout") {
			return plan, false, err
		}
		if _, rollbackErr := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT grep_planning`); rollbackErr != nil {
			return plan, false, rollbackErr
		}
	}
	if _, releaseErr := tx.Exec(ctx, `RELEASE SAVEPOINT grep_planning`); releaseErr != nil {
		return plan, false, releaseErr
	}
	left = time.Until(deadline)
	if left <= 0 {
		return plan, false, context.DeadlineExceeded
	}
	if timeoutErr := setTimeout(ctx, tx, left); timeoutErr != nil {
		return plan, false, timeoutErr
	}
	if err != nil {
		return plan, false, nil
	}
	var plans []struct{ Plan grepCandidatePlan }
	if json.Unmarshal(raw, &plans) != nil || len(plans) != 1 {
		return plan, false, nil
	}
	return plans[0].Plan, true, nil
}

func grepMetadataUseful(f format.Filters) bool {
	return len(f.Kinds) > 0 || len(f.ExcludeKinds) > 0 || len(f.Tools) > 0 || !f.Since.IsZero() || !f.Until.IsZero()
}

func grepMetadataQuery(q *query) string {
	return `SELECT m.id FROM ` + q.source() + ` WHERE ` + q.sql() + ` LIMIT ` + strconv.Itoa(grepMetadataCap+1)
}

func grepMetadataCandidates(ctx context.Context, tx pgx.Tx, f format.Filters, conversations []string) ([]uuid.UUID, bool, error) {
	q := &query{}
	if err := hitFilters(q, f); err != nil {
		return nil, false, err
	}
	q.inConversations(conversations)
	// As in boundedSettings: this read stops at a limit too.
	if _, err := tx.Exec(ctx, `SET LOCAL enable_seqscan=off`); err != nil {
		return nil, false, err
	}
	rows, err := tx.Query(ctx, grepMetadataQuery(q), q.args...)
	if err != nil {
		return nil, false, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, false, err
	}
	if _, err := tx.Exec(ctx, `SET LOCAL enable_seqscan TO DEFAULT`); err != nil {
		return nil, false, err
	}
	if len(ids) > grepMetadataCap {
		return nil, false, nil
	}
	return ids, true, nil
}

// The complete small metadata cohort is probed by primary key before its
// text is evaluated. OFFSET 0 keeps the correlated lookup separate: allowing
// it to flatten would permit the global trigram bitmap to recheck large,
// irrelevant tool bodies before kind/time/session filters are applied.
// Final filters, ordering and the text-qualified cap remain unchanged.
func grepFilteredCandidates(q *query, ids []uuid.UUID, oldest bool) string {
	probes := `unnest(` + q.arg(ids) + `::uuid[]) eligible(id)
 JOIN LATERAL (SELECT * FROM messages WHERE id=eligible.id OFFSET 0) m ON true`
	filteredFrom := probes + strings.TrimPrefix(messagesFirst, "messages m")
	order := ` ORDER BY m.ts DESC NULLS LAST, m.id LIMIT `
	if oldest {
		order = ` ORDER BY ` + oldestFirst + ` LIMIT `
	}
	return `SELECT m.id FROM ` + filteredFrom + ` WHERE ` + q.sql() + order + strconv.Itoa(maxCandidates)
}

// Finite folded alternatives can require expensive whole-body GIN rechecks.
// Keep single literals and unsupported shapes on their existing access path.
func grepMetadataStreamEligible(re *regexp.Regexp) bool {
	if len(re.String()) > maxRegexpLiteralSourceBytes {
		return false
	}
	ast, err := syntax.Parse(re.String(), syntax.Perl)
	if err != nil {
		return false
	}
	if _, ok := regexpLiterals(ast); !ok {
		return false
	}
	if _, ok := foldedLiteralPattern(ast); !ok {
		return false
	}
	var alternate func(*syntax.Regexp) bool
	alternate = func(node *syntax.Regexp) bool {
		if node.Op == syntax.OpAlternate {
			return true
		}
		for _, sub := range node.Sub {
			if alternate(sub) {
				return true
			}
		}
		return false
	}
	return alternate(ast)
}

// Stream the full metadata cohort when it cannot fit the primary-key probe
// list. SQL does not evaluate text before the first cursor page; the existing
// Go matcher verifies each hydrated body. Every visibility filter and the
// chronological order remain intact. A zero limit is an uncapped snapshot.
func grepMetadataStreamQuery(f format.Filters, conversations []string, oldest bool, limit int) (string, []any, error) {
	q := &query{}
	if err := hitFilters(q, f); err != nil {
		return "", nil, err
	}
	q.inConversations(conversations)
	order := " ORDER BY m.ts DESC NULLS LAST,m.id"
	if oldest {
		order = " ORDER BY " + oldestFirst
	}
	if limit > 0 {
		order += " LIMIT " + strconv.Itoa(limit)
	}
	return "SELECT m.id FROM " + q.source() + " WHERE " + q.sql() + order, q.args, nil
}
