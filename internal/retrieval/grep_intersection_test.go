package retrieval

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/flopwire/flopwire/internal/retrieval/format"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestGrepTextAlone(t *testing.T) {
	text := grepCandidatePlan{Node: "Bitmap Index Scan", Index: "messages_text_trgm_idx", Rows: 700}
	span := grepCandidatePlan{Node: "Bitmap Index Scan", Index: "messages_live_kind_ts_idx", Rows: 8000}
	heap := func(rows float64, child grepCandidatePlan) grepCandidatePlan {
		return grepCandidatePlan{Node: "Limit", Plans: []grepCandidatePlan{{Node: "Bitmap Heap Scan", Relation: "messages", Rows: rows, Plans: []grepCandidatePlan{child}}}}
	}
	since := format.Filters{Since: time.Now()}
	for _, tc := range []struct {
		name string
		plan grepCandidatePlan
		f    format.Filters
		want float64
	}{
		{"text index alone", heap(70, text), since, 0.1},
		{"alternatives", heap(70, grepCandidatePlan{Node: "BitmapOr", Rows: 700, Plans: []grepCandidatePlan{text, text}}), since, 0.1},
		{"the range holds most matches", heap(600, text), since, 0},
		{"already intersected", heap(70, grepCandidatePlan{Node: "BitmapAnd", Plans: []grepCandidatePlan{text, span}}), since, 0},
		{"no start time", heap(70, text), format.Filters{Kinds: []string{"user"}}, 0},
		{"superseded rows are not indexed", heap(70, text), format.Filters{Since: since.Since, IncludeSuperseded: true}, 0},
	} {
		if got := grepTextAlone(tc.plan, tc.f); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// Many messages pass the filters: grep intersects at once. Few do: it looks
// them up by id first.
func TestGrepIntersectionOrder(t *testing.T) {
	s, _ := perfCorpus(t, 1, 1)
	ctx := context.Background()
	for _, tc := range []struct {
		messages int
		want     grepIntersect
	}{{100000, grepIntersectsLast}, {1000000, grepIntersectsFirst}} {
		tx, err := s.Pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE pg_class SET reltuples=$1 WHERE oid='messages'::regclass`, tc.messages); err != nil {
			t.Fatal(err)
		}
		if got, err := grepIntersectionOrder(ctx, tx, 0.1); err != nil || got != tc.want {
			t.Errorf("%d messages: order %v, want %v (%v)", tc.messages, got, tc.want, err)
		}
		tx.Rollback(ctx)
	}
}

// A pattern that the statistics do not hold looks rare, and the planner reads
// the text index alone: every message of all history that shares the
// pattern's trigrams has its text checked before its time. Grep, ordinary and
// resumable, checks only those of the range, and finds the same messages.
func TestGrepIntersectsUnknownPattern(t *testing.T) {
	s, _ := perfCorpus(t, 400, 100)
	ctx := context.Background()
	for _, sql := range []string{
		// Every session is still active, so its age does not narrow the list.
		`UPDATE conversation_activity SET last_activity_at=(SELECT max(ts) FROM messages)`,
		`ALTER TABLE messages SET (autovacuum_enabled=false)`,
		`UPDATE messages SET text='zebra quartz '||id::text`,
		`VACUUM messages`,
	} {
		if _, err := s.Pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	f := format.Filters{Kinds: []string{"assistant"}, Since: time.Date(2026, 9, 1, 6, 20, 0, 0, time.UTC)} // the last 21 of 400 minutes
	var want int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM messages WHERE kind='assistant' AND ts>=$1`, f.Since).Scan(&want); err != nil || want == 0 {
		t.Fatalf("want=%d err=%v", want, err)
	}
	budget := grepPlanningBudget
	grepPlanningBudget = 10 * time.Second // a busy machine must not skip the plan
	defer func() { grepPlanningBudget = budget }()
	checked := func(intersect bool) (rows float64) {
		q := &query{}
		q.where("m.text ILIKE " + q.arg("%zebra quartz%"))
		if err := hitFilters(q, f); err != nil {
			t.Fatal(err)
		}
		tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if intersect {
			iq, err := grepIntersected(ctx, tx, q, regexp.MustCompile(`(?i)zebra quartz`), false, time.Now().Add(10*time.Second))
			if err != nil || iq == nil {
				t.Fatalf("not intersected: %v", err)
			}
			if iq.conds[0] != "m.text ~ $1" || q.conds[0] != "m.text ILIKE $1" || q.args[0] != "%zebra quartz%" {
				t.Fatalf("conditions: %v from %v %v", iq.conds, q.conds, q.args)
			}
			q = iq
		}
		var plans []struct{ Plan heapPlan }
		if err := tx.QueryRow(ctx, `EXPLAIN (ANALYZE,FORMAT JSON) `+grepCandidates(q, false), q.args...).Scan(&plans); err != nil {
			t.Fatal(err)
		}
		return plans[0].Plan.checked()
	}
	if all := checked(false); all < 10*float64(want) {
		t.Fatalf("the corpus does not tempt the planner: %v messages checked for %d", all, want)
	}
	if n := checked(true); n > 2*float64(want) {
		t.Fatalf("%v messages checked for %d matches", n, want)
	}

	// The same holds for a range far from the newest message.
	recent := f
	f.Since, f.Until = time.Date(2026, 9, 1, 1, 0, 0, 0, time.UTC), time.Date(2026, 9, 1, 1, 20, 0, 0, time.UTC)
	if n := checked(true); n == 0 || n > 1200 {
		t.Fatalf("an old range: %v messages checked for about 500 matches", n)
	}
	f = recent

	tr := &intersectionTrace{}
	cfg := s.Pool.Config()
	cfg.ConnConfig.Tracer = tr
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	traced := &Store{Pool: pool, GrepContinuations: NewGrepContinuations(pool)}
	defer traced.GrepContinuations.Close()
	page, err := traced.Grep(ctx, format.GrepQuery{Pattern: "zebra quartz", Limit: 500}, f)
	if err != nil || page.Truncated || page.Total != want || tr.count() != 1 {
		t.Fatalf("total=%d want=%d truncated=%v intersected=%d err=%v", page.Total, want, page.Truncated, tr.count(), err)
	}
	f.Owner = "test-owner"
	q := format.GrepQuery{Pattern: "zebra quartz", Limit: 500, Continue: true, Authority: "intersection-test"}
	got := 0
	for pages := 0; ; pages++ {
		if pages > 100 {
			t.Fatal("continuation did not exhaust")
		}
		page := walkPage(t, traced, q, f)
		got += len(page.Hits)
		if page.Scan.Status == "complete" {
			break
		}
		q.Cursor = page.Scan.NextCursor
	}
	if got != want || tr.count() != 2 {
		t.Fatalf("resumable: hits=%d want=%d intersected=%d", got, want, tr.count())
	}

	// A plan that calls for the id lookup: with few messages ordinary grep
	// uses it and does not intersect. Resumable grep has no use for the ids.
	chooseGrep = func(grepCandidatePlan, format.Filters) grepChoice { return grepProbesMetadata }
	defer func() { chooseGrep = grepChoiceFor }()
	f.Owner = ""
	page, err = traced.Grep(ctx, format.GrepQuery{Pattern: "zebra quartz", Limit: 500}, f)
	if err != nil || page.Truncated || page.Total != want || tr.count() != 2 || tr.lookups() != 1 {
		t.Fatalf("lookup first: total=%d want=%d intersected=%d lookups=%d err=%v", page.Total, want, tr.count(), tr.lookups(), err)
	}
	f.Owner = "test-owner"
	first := walkPage(t, traced, format.GrepQuery{Pattern: "zebra quartz", Limit: 5, Continue: true, Authority: "intersection-test-2"}, f)
	if len(first.Hits) == 0 || tr.count() != 3 || tr.lookups() != 1 {
		t.Fatalf("resumable: hits=%d intersected=%d lookups=%d", len(first.Hits), tr.count(), tr.lookups())
	}
}

// heapPlan is an executed plan's reads of messages.
type heapPlan struct {
	Node     string     `json:"Node Type"`
	Relation string     `json:"Relation Name"`
	Rows     float64    `json:"Actual Rows"`
	Filtered float64    `json:"Rows Removed by Filter"`
	Recheck  float64    `json:"Rows Removed by Index Recheck"`
	Plans    []heapPlan `json:"Plans"`
}

func (p heapPlan) checked() (rows float64) {
	if p.Relation == "messages" {
		rows = p.Rows + p.Filtered + p.Recheck
	}
	for _, child := range p.Plans {
		rows += child.checked()
	}
	return rows
}

// intersectionTrace counts candidate cursors that carry grepIntersection, and
// lookups of the ids that pass the filters.
type intersectionTrace struct {
	mu     sync.Mutex
	n, ids int
}

func (tr *intersectionTrace) lookups() int {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	return tr.ids
}

func (tr *intersectionTrace) count() int {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	return tr.n
}

func (tr *intersectionTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	switch {
	case strings.HasPrefix(data.SQL, "DECLARE") && strings.Contains(data.SQL, grepIntersection):
		tr.n++
	case strings.HasSuffix(data.SQL, " LIMIT "+strconv.Itoa(grepMetadataCap+1)):
		tr.ids++
	}
	return ctx
}
func (*intersectionTrace) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}
