package retrieval

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/flopwire/flopwire/internal/retrieval/format"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestGrepIntersectionUseful(t *testing.T) {
	text := grepCandidatePlan{Node: "Bitmap Index Scan", Index: "messages_text_trgm_idx", Rows: 696}
	span := grepCandidatePlan{Node: "Bitmap Index Scan", Index: "messages_live_kind_ts_idx", Rows: 8000}
	heap := func(rows float64, child grepCandidatePlan) grepCandidatePlan {
		return grepCandidatePlan{Node: "Limit", Plans: []grepCandidatePlan{{Node: "Bitmap Heap Scan", Relation: "messages", Rows: rows, Plans: []grepCandidatePlan{child}}}}
	}
	since := format.Filters{Since: time.Now()}
	for _, tc := range []struct {
		name string
		plan grepCandidatePlan
		f    format.Filters
		want bool
	}{
		{"text index alone", heap(50, text), since, true},
		{"alternatives", heap(50, grepCandidatePlan{Node: "BitmapOr", Rows: 696, Plans: []grepCandidatePlan{text, text}}), since, true},
		{"the range holds most matches", heap(600, text), since, false},
		{"already intersected", heap(50, grepCandidatePlan{Node: "BitmapAnd", Plans: []grepCandidatePlan{text, span}}), since, false},
		{"no start time", heap(50, text), format.Filters{Kinds: []string{"user"}}, false},
		{"superseded rows are not indexed", heap(50, text), format.Filters{Since: since.Since, IncludeSuperseded: true}, false},
	} {
		if got := grepIntersectionUseful(tc.plan, tc.f); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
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
			if choice, err := grepPlanChoice(ctx, tx, q, f, false, time.Now().Add(10*time.Second)); err != nil || choice != grepIntersects {
				t.Fatalf("choice=%v err=%v", choice, err)
			}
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

// intersectionTrace counts candidate cursors that carry grepIntersection.
type intersectionTrace struct {
	mu sync.Mutex
	n  int
}

func (tr *intersectionTrace) count() int {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	return tr.n
}

func (tr *intersectionTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	if strings.HasPrefix(data.SQL, "DECLARE") && strings.Contains(data.SQL, grepIntersection) {
		tr.mu.Lock()
		tr.n++
		tr.mu.Unlock()
	}
	return ctx
}
func (*intersectionTrace) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}
