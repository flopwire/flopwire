package retrieval

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/flopwire/flopwire/internal/perfguard"
	"github.com/flopwire/flopwire/internal/retrieval/format"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// searchedKinds names every kind the table admits but injected: a kind added
// to the table and not here would vanish from searches that set since.
func TestSearchedKindsCoverSchema(t *testing.T) {
	s, _ := perfCorpus(t, 1, 1)
	var def string
	if err := s.Pool.QueryRow(context.Background(), `SELECT pg_get_constraintdef(oid) FROM pg_constraint
		WHERE conrelid='messages'::regclass AND conname='messages_kind_check'`).Scan(&def); err != nil {
		t.Fatal(err)
	}
	names := func(s string) []string {
		var out []string
		for _, m := range regexp.MustCompile(`'([a-z_]+)'`).FindAllStringSubmatch(s, -1) {
			out = append(out, m[1])
		}
		slices.Sort(out)
		return out
	}
	got := append(names(searchedKinds), "injected")
	slices.Sort(got)
	if want := names(def); !reflect.DeepEqual(got, want) {
		t.Fatalf("searchedKinds and injected are %v; the table admits %v", got, want)
	}
}

// mixedCorpus is a perfCorpus whose rows differ in every way a filter can
// see, with words of different frequencies.
func mixedCorpus(t *testing.T) *Store {
	t.Helper()
	s, _ := perfCorpus(t, 40, 40)
	for _, sql := range []string{
		`UPDATE messages SET text=text||CASE WHEN ordinal%2=0 THEN ' alpha' ELSE '' END||CASE WHEN ordinal%3=0 THEN ' beta' ELSE '' END||
			CASE WHEN ordinal%7=0 THEN ' gamma' ELSE '' END||CASE WHEN ordinal%11=0 THEN ' red blue' ELSE ' blue red' END||CASE WHEN ordinal=13 THEN ' re-run' ELSE '' END`,
		`UPDATE messages SET ts=NULL WHERE ordinal%19=0`,
		`UPDATE messages SET ts='2026-09-01 00:20Z' WHERE ordinal%5=0`,
		`UPDATE messages SET superseded=true WHERE ordinal=2`,
		`UPDATE messages SET on_active_path=false WHERE ordinal=3`,
		`UPDATE messages SET kind='injected' WHERE ordinal=4`,
		`UPDATE messages SET kind='agent_message' WHERE ordinal=6`,
		`UPDATE conversations SET hidden_at=now() WHERE id=md5('c22')::uuid`,
		`UPDATE conversations SET parent_native_session_id=md5('s30'),depth=1 WHERE id=md5('c31')::uuid`,
		`UPDATE conversation_activity a SET last_activity_at=GREATEST(a.last_activity_at,x.newest)
			FROM (SELECT conversation_id,max(ts) newest FROM messages GROUP BY 1) x WHERE x.conversation_id=a.conversation_id`,
		`VACUUM ANALYZE`,
	} {
		if _, err := s.Pool.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func boundedFilters() []format.Filters {
	since := time.Date(2026, 9, 1, 0, 18, 0, 0, time.UTC)
	return []format.Filters{
		{Since: since},
		{Since: since, Kinds: []string{"user", "assistant"}},
		{Since: since, Kinds: []string{"injected"}},
		{Since: since, ExcludeKinds: []string{"tool_result"}},
		{Since: since, Until: since.Add(10 * time.Minute)},
		{Since: since, ExcludeSubagents: true},
		{Since: since, Kinds: []string{"missing"}},
		{Since: since, IncludeSuperseded: true, IncludeBranches: true},
		{Session: "SESSION"},
	}
}

func resolveTestSession(t *testing.T, s *Store, f *format.Filters) {
	t.Helper()
	if f.Session != "" {
		if err := s.Pool.QueryRow(context.Background(), `SELECT md5('s30')`).Scan(&f.Session); err != nil {
			t.Fatal(err)
		}
	}
}

// One pass over the scope counts what a probe per strategy counts.
func TestSearchTermsMatchProbes(t *testing.T) {
	s := mixedCorpus(t)
	ctx := context.Background()
	matches := []format.SearchMatch{
		{Words: []string{"alpha", "beta", "gamma", "vanished", "re-run"}},
		{Words: []string{"alpha", "gamma"}, Phrases: []string{"red blue"}},
		{Words: []string{"alpha"}, Phrases: []string{"no such phrase"}},
	}
	for i, f := range boundedFilters() {
		resolveTestSession(t, s, &f)
		for j, full := range matches {
			t.Run(fmt.Sprintf("filter=%d/match=%d", i, j), func(t *testing.T) {
				tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
				if err != nil {
					t.Fatal(err)
				}
				defer tx.Rollback(ctx)
				terms, err := loadSearchTerms(ctx, tx, full, f, nil)
				if err != nil || terms == nil {
					t.Fatalf("terms=%v err=%v", terms, err)
				}
				for subset := 1; subset < 1<<len(full.Words); subset++ {
					for _, phrases := range [][]string{nil, full.Phrases} {
						m := format.SearchMatch{Phrases: phrases}
						for w, word := range full.Words {
							if subset>>w&1 == 1 {
								m.Words = append(m.Words, word)
							}
						}
						q := &query{}
						searchConditions(q, m)
						if err := hitFilters(q, f); err != nil {
							t.Fatal(err)
						}
						var want int
						if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+from+` WHERE `+q.sql(), q.args...).Scan(&want); err != nil {
							t.Fatal(err)
						}
						if got, ok := terms.count(m, 1<<30); !ok || got != want {
							t.Fatalf("%+v: pass=%d (ok=%v) probe=%d", m, got, ok, want)
						}
						if got, _ := terms.count(m, 1); got != min(want, 1) {
							t.Fatalf("%+v: capped count %d", m, got)
						}
					}
				}
			})
		}
	}
}

func TestSearchTermKeys(t *testing.T) {
	long := make([]string, searchTermMax+1)
	for i := range long {
		long[i] = fmt.Sprintf("w%d", i)
	}
	for _, tc := range []struct {
		m    format.SearchMatch
		want []string
	}{
		{format.SearchMatch{Words: []string{"a", "b"}, Phrases: []string{"a"}}, []string{"a", "b", `"a"`}},
		{format.SearchMatch{Phrases: []string{"a b"}}, nil},
		{format.SearchMatch{Words: long}, nil},
	} {
		if got := searchTermKeys(tc.m); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%+v: %v, want %v", tc.m, got, tc.want)
		}
	}
}

// Over its row bound the pass answers only what it has seen enough of, and the
// search answers the rest through probes.
func TestSearchTermsOverBound(t *testing.T) {
	s, _ := perfCorpus(t, 1, searchTermRows+1)
	ctx := context.Background()
	f := format.Filters{Since: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)}
	load := func() *searchTerms {
		t.Helper()
		tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		terms, err := loadSearchTerms(ctx, tx, format.SearchMatch{Words: []string{"step", "vanished"}}, f, nil)
		if err != nil || terms == nil {
			t.Fatalf("terms=%v err=%v", terms, err)
		}
		return terms
	}
	common, rare := format.SearchMatch{Words: []string{"step"}}, format.SearchMatch{Words: []string{"vanished"}}
	over := load()
	if n, ok := over.count(common, format.SearchProbeCap); !ok || n != format.SearchProbeCap {
		t.Fatalf("a common word needs a probe: n=%d ok=%v", n, ok)
	}
	if n, ok := over.count(rare, 1); ok {
		t.Fatalf("a part of the scope proved a word absent: n=%d", n)
	}
	page, err := s.Search(ctx, format.SearchQuery{Query: "step 7 vanished", Limit: 5}, f)
	if err != nil || page.Truncated || len(page.Hits) == 0 {
		t.Fatalf("fallback: %+v %v", page, err)
	}
	if _, err := s.Pool.Exec(ctx, `DELETE FROM messages WHERE ordinal=0`); err != nil {
		t.Fatal(err)
	}
	if n, ok := load().count(rare, 1); !ok || n != 0 {
		t.Fatalf("at its bound the pass is complete: n=%d ok=%v", n, ok)
	}
}

// Reading the kind and time range selects the same messages in the same order.
func TestGrepRangeCandidatesEquivalent(t *testing.T) {
	s := mixedCorpus(t)
	ctx := context.Background()
	for i, f := range boundedFilters() {
		if !grepRangeEligible(f) {
			continue
		}
		for _, oldest := range []bool{false, true} {
			t.Run(fmt.Sprintf("filter=%d/oldest=%v", i, oldest), func(t *testing.T) {
				tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
				if err != nil {
					t.Fatal(err)
				}
				defer tx.Rollback(ctx)
				q := &query{}
				q.where("m.text ILIKE " + q.arg("%alpha%"))
				if err := hitFilters(q, f); err != nil {
					t.Fatal(err)
				}
				want := filteredCandidateIDs(t, tx, grepCandidates(q, oldest), q.args...)
				var convs []string
				if err := tx.QueryRow(ctx, `SELECT array_agg(id::text) FROM conversations`).Scan(&convs); err != nil {
					t.Fatal(err)
				}
				got := filteredCandidateIDs(t, tx, grepRangeCandidates(q, f, convs, oldest, maxCandidates), q.args...)
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("range read %d messages, want %d", len(got), len(want))
				}
			})
		}
	}
}

func TestGrepRangeCost(t *testing.T) {
	text := func(cost float64) grepCandidatePlan {
		return grepCandidatePlan{Node: "Bitmap Index Scan", Index: "messages_text_trgm_idx", Rows: 10, Cost: cost}
	}
	span := grepCandidatePlan{Node: "Bitmap Index Scan", Index: "messages_live_kind_ts_idx", Rows: 8000, Cost: 300}
	for _, tc := range []struct {
		name   string
		plans  []grepCandidatePlan
		dearer bool
	}{
		{"common pattern", []grepCandidatePlan{text(9000), span}, true},
		{"common alternatives", []grepCandidatePlan{{Node: "BitmapOr", Cost: 9000, Plans: []grepCandidatePlan{text(4500), text(4500)}}, span}, true},
		{"rare pattern", []grepCandidatePlan{text(200), span}, false},
		{"another index", []grepCandidatePlan{text(9000), {Node: "Bitmap Index Scan", Index: "messages_default_filter_idx", Rows: 10}}, false},
	} {
		rows, _, dearer := grepRangeCost(grepCandidatePlan{Node: "Limit", Plans: []grepCandidatePlan{{Node: "BitmapAnd", Plans: tc.plans}}})
		if dearer != tc.dearer || dearer && rows != span.Rows {
			t.Fatalf("%s: rows=%v dearer=%v", tc.name, rows, dearer)
		}
	}
}

func TestGrepChoiceFor(t *testing.T) {
	plan := func(text, rows float64) grepCandidatePlan {
		return grepCandidatePlan{Node: "BitmapAnd", Plans: []grepCandidatePlan{
			{Node: "Bitmap Index Scan", Index: "messages_text_trgm_idx", Cost: text, Rows: text / 10},
			{Node: "Bitmap Index Scan", Index: "messages_live_kind_ts_idx", Rows: rows, Cost: 300}}}
	}
	since := format.Filters{Since: time.Now()}
	for _, tc := range []struct {
		name string
		plan grepCandidatePlan
		f    format.Filters
		want grepChoice
	}{
		{"common pattern in a range", plan(90000, 8000), since, grepReadsRange},
		{"range over the cap", plan(90000, grepMetadataCap+1), since, grepProbesMetadata},
		{"no start time", plan(90000, 8000), format.Filters{Kinds: []string{"assistant"}}, grepProbesMetadata},
		{"superseded rows are not indexed", plan(90000, 8000), format.Filters{Since: since.Since, IncludeSuperseded: true}, grepProbesMetadata},
		{"rare pattern", plan(200, 8000), since, grepKeepsPlan},
		{"a kind far larger than its filtered conversations", plan(9000, 700000), format.Filters{Kinds: []string{"assistant"}}, grepProbesMetadata},
		{"rare pattern in a large kind", plan(200, 700000), format.Filters{Kinds: []string{"assistant"}}, grepKeepsPlan},
	} {
		if got := grepChoiceFor(tc.plan, tc.f); got != tc.want {
			t.Fatalf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A search bounded by time reads that range's messages, however much older
// history holds the same words.
func TestSearchSinceScalingConstant(t *testing.T) {
	perfguard.AssertScaling(t, perfguard.Constant, 500, 8, func(t testing.TB, n int) perfguard.Cost {
		n = max(n, 5)
		s, counter := perfCorpus(t, n, 4)
		if _, err := s.Pool.Exec(context.Background(), `VACUUM ANALYZE`); err != nil {
			t.Fatal(err)
		}
		since := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(n-4) * time.Minute)
		cost := perfguard.Measure(t, s.Pool, counter, func() {
			page, err := s.Search(context.Background(), format.SearchQuery{Query: "step session vanished", Limit: 50}, format.Filters{Since: since})
			if err != nil || page.Truncated || len(page.Hits) != 20 || !strings.Contains(strings.Join(page.Notes, " "), "session") {
				t.Fatalf("search: %v (page %+v)", err, page)
			}
		})
		cost.Tables = map[string]perfguard.TableCost{"public.messages": cost.Tables["public.messages"]}
		return cost
	})
}

// Postgres drops a tag, an entity or punctuation whole. A query with other
// words ignores such a term, so the pass must not count it as missing.
func TestSearchTermsDroppedByParser(t *testing.T) {
	s := mixedCorpus(t)
	ctx := context.Background()
	f := format.Filters{Since: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)}
	for _, term := range []string{`"<div>"`, `"</system-note>"`, `"&nbsp;"`, `"--"`, `*`} {
		bounded, err := s.Search(ctx, format.SearchQuery{Query: "alpha vanished " + term, Limit: 5}, f)
		if err != nil {
			t.Fatal(err)
		}
		if len(bounded.Hits) == 0 || !strings.Contains(strings.Join(bounded.Notes, " "), "alpha") {
			t.Fatalf("%s: a dropped term hid the matches: %+v", term, bounded)
		}
	}
}

// Ranking ids first and loading the page's rows after keeps the order of one
// query that did both, through ties and undated messages, in every sort.
func TestRankOrderMatchesOneStage(t *testing.T) {
	s := mixedCorpus(t)
	ctx := context.Background()
	if _, err := s.Pool.Exec(ctx, `UPDATE messages SET ts='2026-09-01 00:30Z' WHERE ordinal%3=0`); err != nil {
		t.Fatal(err)
	}
	orders := map[string]string{
		"":                `score DESC, m.ts DESC NULLS LAST, m.id`,
		format.SortNewest: `m.ts DESC NULLS LAST, m.id`,
		format.SortOldest: `m.ts NULLS LAST, m.id`,
	}
	for sort, order := range orders {
		for i, f := range append(boundedFilters(), format.Filters{}) {
			resolveTestSession(t, s, &f)
			f.Sort = sort
			q := &query{}
			tsq := searchConditions(q, format.SearchMatch{Words: []string{"alpha"}})
			if err := hitFilters(q, f); err != nil {
				t.Fatal(err)
			}
			rows, err := s.Pool.Query(ctx, `SELECT m.id::text,m.content_sha,ts_rank_cd(m.tsv,websearch_to_tsquery('simple',`+tsq+`))
				* CASE WHEN m.kind IN ('user','assistant','agent_message') THEN `+fmt.Sprint(conversationBoost)+` ELSE 1 END AS score
				FROM `+from+` WHERE `+q.sql()+` ORDER BY `+order+` LIMIT 60`, q.args...)
			if err != nil {
				t.Fatal(err)
			}
			var want []string
			seen := map[string]bool{}
			for rows.Next() {
				var id string
				var sha []byte
				var score float64
				if err := rows.Scan(&id, &sha, &score); err != nil {
					t.Fatal(err)
				}
				if !seen[string(sha)] && len(want) < 20 {
					want = append(want, id)
				}
				seen[string(sha)] = true
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			page, err := s.Search(ctx, format.SearchQuery{Query: "alpha", Limit: 20}, f)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, h := range page.Hits {
				got = append(got, h.MessageID)
			}
			if !slices.Equal(got, want) {
				t.Fatalf("sort=%q filter=%d:\n got %v\nwant %v", sort, i, got, want)
			}
		}
	}
}

// Above searchRankCap matches, relevance ranks exactly the newest ones and
// says so; at the cap, and in an order of time, nothing is left out.
func TestRankNewestMatches(t *testing.T) {
	s := mixedCorpus(t)
	ctx := context.Background()
	// The oldest dated match ranks first by far.
	if _, err := s.Pool.Exec(ctx, `UPDATE messages SET ts='2026-08-01 00:00Z',text=repeat('alpha ',50)||id::text
		WHERE id=(SELECT m.id FROM messages m JOIN conversations c ON c.id=m.conversation_id
			WHERE m.kind='user' AND m.ordinal%2=0 AND NOT m.superseded AND m.on_active_path IS NOT FALSE AND c.hidden_at IS NULL ORDER BY m.id LIMIT 1)`); err != nil {
		t.Fatal(err)
	}
	var best string
	if err := s.Pool.QueryRow(ctx, `SELECT id::text FROM messages WHERE ts='2026-08-01 00:00Z'`).Scan(&best); err != nil {
		t.Fatal(err)
	}
	search := func(f format.Filters) *format.Page {
		t.Helper()
		page, err := s.Search(ctx, format.SearchQuery{Query: "alpha", Limit: 20}, f)
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	var ids []string
	q := &query{}
	searchConditions(q, format.SearchMatch{Words: []string{"alpha"}})
	if err := hitFilters(q, format.Filters{}); err != nil {
		t.Fatal(err)
	}
	if err := s.Pool.QueryRow(ctx, `SELECT array_agg(m.id::text ORDER BY m.ts DESC NULLS LAST,m.id) FROM `+from+` WHERE `+q.sql(), q.args...).Scan(&ids); err != nil {
		t.Fatal(err)
	}
	defer func(n int) { searchRankCap = n }(searchRankCap)

	searchRankCap = len(ids)
	if page := search(format.Filters{}); page.Hits[0].MessageID != best || len(page.Notes) != 0 {
		t.Fatalf("at the cap: first hit %s, want %s; notes %q", page.Hits[0].MessageID, best, page.Notes)
	}
	searchRankCap = 30
	page := search(format.Filters{})
	if len(page.Notes) != 1 || !strings.HasPrefix(page.Notes[0], "ranked only the newest 30 matches") {
		t.Fatalf("over the cap: notes %q", page.Notes)
	}
	if len(page.Hits) == 0 {
		t.Fatal("over the cap: no hits")
	}
	for _, h := range page.Hits {
		if !slices.Contains(ids[:30], h.MessageID) {
			t.Fatalf("hit %s is not among the newest 30 matches", h.MessageID)
		}
	}
	// Among them the order is that of the scores, and pages neither repeat
	// nor skip a hit.
	var want []string
	if err := s.Pool.QueryRow(ctx, `SELECT array_agg(id::text ORDER BY score DESC,ts DESC NULLS LAST,id) FROM (
		SELECT DISTINCT ON (content_sha) id,ts,score FROM (SELECT id,ts,content_sha,ts_rank_cd(tsv,websearch_to_tsquery('simple','alpha'))
			* CASE WHEN kind IN ('user','assistant','agent_message') THEN 1.5 ELSE 1 END AS score FROM messages WHERE id=ANY($1::uuid[])) x
		ORDER BY content_sha,score DESC,ts DESC NULLS LAST,id) y`, ids[:30]).Scan(&want); err != nil {
		t.Fatal(err)
	}
	var got []string
	for offset := 0; offset < 30; offset += 7 {
		page, err := s.Search(ctx, format.SearchQuery{Query: "alpha", Limit: 7, Offset: offset}, format.Filters{})
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range page.Hits {
			got = append(got, h.MessageID)
		}
		if page.Next == 0 {
			break
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("pages over the cap:\n got %v\nwant %v", got, want)
	}
	// A filter applies before the cap, so matches it selects are all ranked.
	if page := search(format.Filters{Until: time.Date(2026, 8, 2, 0, 0, 0, 0, time.UTC)}); len(page.Notes) != 0 || len(page.Hits) != 1 || page.Hits[0].MessageID != best {
		t.Fatalf("filtered: %d hits, notes %q", len(page.Hits), page.Notes)
	}
	for _, sort := range []string{format.SortNewest, format.SortOldest} {
		if page := search(format.Filters{Sort: sort}); len(page.Notes) != 0 || len(page.Hits) == 0 {
			t.Fatalf("sort %s: %d hits, notes %q", sort, len(page.Hits), page.Notes)
		}
	}
}

// Grep, ordinary and resumable, runs the range read once it is chosen, and
// finds every match.
func TestGrepReadsRange(t *testing.T) {
	s, _ := perfCorpus(t, 200, 100)
	ctx := context.Background()
	for _, sql := range []string{
		`UPDATE messages SET kind=CASE WHEN ordinal%10=0 THEN 'assistant' ELSE 'tool_result' END,
			text=CASE WHEN ordinal%7=0 THEN 'commonneedle ' ELSE 'ordinary ' END||id::text`,
		`UPDATE conversation_activity a SET last_activity_at=GREATEST(a.last_activity_at,x.newest)
			FROM (SELECT conversation_id,max(ts) newest FROM messages GROUP BY 1) x WHERE x.conversation_id=a.conversation_id`,
		`VACUUM ANALYZE`,
	} {
		if _, err := s.Pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	var since time.Time
	if err := s.Pool.QueryRow(ctx, `SELECT max(ts)-interval '20 minutes' FROM messages`).Scan(&since); err != nil {
		t.Fatal(err)
	}
	tr := &declareTrace{}
	cfg := s.Pool.Config()
	cfg.ConnConfig.Tracer = tr
	chooseGrep = func(_ grepCandidatePlan, f format.Filters) grepChoice {
		if !grepRangeEligible(f) {
			t.Errorf("not eligible: %+v", f)
		}
		return grepReadsRange
	}
	defer func() { chooseGrep = grepChoiceFor }()
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	traced := &Store{Pool: pool, GrepContinuations: NewGrepContinuations(pool)}
	defer traced.GrepContinuations.Close()
	f := format.Filters{Agent: "claude", Kinds: []string{"assistant"}, Since: since}
	var want int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM messages WHERE kind='assistant' AND ts>=$1 AND text LIKE 'commonneedle%'`, since).Scan(&want); err != nil || want == 0 {
		t.Fatalf("want=%d err=%v", want, err)
	}
	page, err := traced.Grep(ctx, format.GrepQuery{Pattern: "commonneedle", Limit: 500}, f)
	if err != nil || page.Truncated || page.Total != want {
		t.Fatalf("total=%d want=%d truncated=%v err=%v", page.Total, want, page.Truncated, err)
	}
	if tr.ranged != 1 {
		t.Fatalf("ordinary grep did not read the range: %+v", tr)
	}
	f.Owner = "test-owner"
	q := format.GrepQuery{Pattern: "commonneedle|othertext", Limit: 500, Continue: true, Authority: "range-test"}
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
	if got != want || tr.ranged != 2 {
		t.Fatalf("resumable: hits=%d want=%d trace=%+v", got, want, tr)
	}
}

// declareTrace counts candidate cursors that read the kind and time range.
type declareTrace struct {
	mu     sync.Mutex
	ranged int
}

func (tr *declareTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if strings.Contains(data.SQL, "DECLARE") && strings.Contains(data.SQL, "OFFSET 0) m") {
		tr.ranged++
	}
	return ctx
}
func (*declareTrace) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// No oldest-first candidate query can read one kind in index order, however
// dear the planner believes a sort is.
func TestOldestFirstDoesNotWalkIndex(t *testing.T) {
	s, _ := perfCorpus(t, 20, 20)
	ctx := context.Background()
	for _, sql := range []string{`UPDATE messages SET kind='tool_call'`, `VACUUM ANALYZE`} {
		if _, err := s.Pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SET LOCAL enable_sort=off`); err != nil {
		t.Fatal(err)
	}
	plan := func(sql string, args []any) string {
		t.Helper()
		rows, err := tx.Query(ctx, `EXPLAIN `+sql, args...)
		if err != nil {
			t.Fatal(err)
		}
		lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(lines, "\n")
	}
	q := &query{}
	q.where("m.text ILIKE '%step%'")
	if err := hitFilters(q, format.Filters{Kinds: []string{"tool_call"}}); err != nil {
		t.Fatal(err)
	}
	const walk = "Presorted Key"
	if p := plan(`SELECT m.id FROM messages m WHERE `+q.sql()+` ORDER BY m.ts,m.id LIMIT 20`, q.args); !strings.Contains(p, walk) {
		t.Fatalf("the plain sort key does not walk the index, so this test proves nothing:\n%s", p)
	}
	if p := plan(`SELECT m.id FROM messages m WHERE `+q.sql()+` ORDER BY `+oldestFirst+` LIMIT 20`, q.args); strings.Contains(p, walk) {
		t.Fatalf("walks the index:\n%s", p)
	}
	if p := plan(grepCandidates(q, true), q.args); strings.Contains(p, walk) {
		t.Fatalf("grep walks the index:\n%s", p)
	}
}

// Without statistics, as in a table that was just filled, a kind and time range
// and a filter on conversations each look like one row to the planner. No query
// may then read the range once per conversation.
func TestMissingStatisticsReadRangeOnce(t *testing.T) {
	s, _ := perfCorpus(t, 60, 60)
	ctx := context.Background()
	for _, sql := range []string{
		`ALTER TABLE messages SET (autovacuum_enabled=false)`,
		`ALTER TABLE conversations SET (autovacuum_enabled=false)`,
		`UPDATE messages SET ts=ts+interval '90 days' WHERE conversation_id IN (SELECT md5('c'||i)::uuid FROM generate_series(21,60) i)`,
		`UPDATE conversations SET agent='codex' WHERE id IN (SELECT md5('c'||i)::uuid FROM generate_series(41,60) i)`,
		`UPDATE conversation_activity a SET last_activity_at=x.newest
			FROM (SELECT conversation_id,max(ts) newest FROM messages GROUP BY 1) x WHERE x.conversation_id=a.conversation_id`,
		`DELETE FROM pg_statistic WHERE starelid IN ('messages'::regclass,'conversations'::regclass)`,
		`UPDATE pg_class SET reltuples=-1,relpages=0 WHERE oid IN ('messages'::regclass,'conversations'::regclass)`,
	} {
		if _, err := s.Pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	tr := &messagesTrace{}
	cfg := s.Pool.Config()
	cfg.ConnConfig.Tracer = tr
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	traced := &Store{Pool: pool, GrepContinuations: NewGrepContinuations(pool)}
	defer traced.GrepContinuations.Close()
	f := format.Filters{Agent: "codex", Kinds: []string{"tool_result"}, Since: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), Owner: "test-owner"}
	kindOnly := f
	kindOnly.Since = time.Time{}
	const want = 20 * 15 // the codex conversations' tool results
	for name, run := range map[string]func() (int, error){
		"grep, no start time": func() (int, error) {
			page, err := traced.Grep(ctx, format.GrepQuery{Pattern: "of session", Fixed: true, Limit: 500}, kindOnly)
			return page.Total, err
		},
		"search, no start time": func() (int, error) {
			page, err := traced.Search(ctx, format.SearchQuery{Query: "session", Limit: 100}, kindOnly)
			return 3 * len(page.Hits), err
		},
		"grep": func() (int, error) {
			page, err := traced.Grep(ctx, format.GrepQuery{Pattern: "of session", Fixed: true, Limit: 500}, f)
			return page.Total, err
		},
		"resumable grep": func() (int, error) {
			page := walkPage(t, traced, format.GrepQuery{Pattern: "step|other", Limit: 500, Continue: true, Authority: "stale-test"}, f)
			return want / 20 * len(page.Hits), nil // a page holds 20
		},
		"search": func() (int, error) {
			page, err := traced.Search(ctx, format.SearchQuery{Query: "session", Limit: 100}, f)
			return 3 * len(page.Hits), err
		},
		"relaxed search": func() (int, error) {
			page, err := traced.Search(ctx, format.SearchQuery{Query: "session absent step missing", Limit: 100}, f)
			return 3 * len(page.Hits), err
		},
	} {
		tr.statements = nil
		if got, err := run(); err != nil || got != want {
			t.Errorf("%s: %d hits, want %d (err %v)", name, got, want, err)
		}
		read := 0
		for _, st := range tr.statements {
			var raw []byte
			if err := s.Pool.QueryRow(ctx, `EXPLAIN (ANALYZE, FORMAT JSON) `+st.sql, st.args...).Scan(&raw); err != nil {
				t.Fatalf("%s: %v\n%s", name, err, st.sql)
			}
			var plans []struct{ Plan loopPlan }
			if err := json.Unmarshal(raw, &plans); err != nil {
				t.Fatal(err)
			}
			if n := plans[0].Plan.scans(); n > 1 {
				t.Errorf("%s read messages %v times:\n%s", name, n, st.sql)
			} else if n == 1 {
				read++
			}
		}
		if read == 0 {
			t.Errorf("%s: none of %d statements scanned messages", name, len(tr.statements))
		}
	}
}

type loopPlan struct {
	Relation string  `json:"Relation Name"`
	Index    string  `json:"Index Name"`
	Loops    float64 `json:"Actual Loops"`
	Plans    []loopPlan
}

// scans is how often the plan ran a scan of messages that is not a lookup by
// id.
func (p loopPlan) scans() float64 {
	n := 0.0
	if p.Relation == "messages" && p.Index != "messages_pkey" {
		n = p.Loops
	}
	for _, child := range p.Plans {
		n = max(n, child.scans())
	}
	return n
}

// messagesTrace keeps the statements that select messages by kind.
type messagesTrace struct {
	mu         sync.Mutex
	statements []tracedStatement
}

type tracedStatement struct {
	sql  string
	args []any
}

func (tr *messagesTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	// A cursor stays a cursor: Postgres plans it for its first rows.
	if (strings.HasPrefix(data.SQL, "SELECT") || strings.HasPrefix(data.SQL, "DECLARE")) && strings.Contains(data.SQL, "m.kind=") {
		tr.statements = append(tr.statements, tracedStatement{data.SQL, data.Args})
	}
	return ctx
}
func (*messagesTrace) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// A probe stops at its limit. The planner must not count on that to scan the
// table from its oldest message for matches in a recent range.
func TestBoundedProbesSkipOldMessages(t *testing.T) {
	s, _ := perfCorpus(t, 400, 50)
	ctx := context.Background()
	plan := func(tx pgx.Tx, f format.Filters, conversations []string) string {
		q := &query{}
		searchConditions(q, format.SearchMatch{Words: []string{"session"}})
		if err := searchFilters(q, f, conversations); err != nil {
			t.Fatal(err)
		}
		rows, err := tx.Query(ctx, `EXPLAIN SELECT count(*) FROM (SELECT m.id FROM `+q.source()+` WHERE `+q.sql()+` LIMIT 5) matches`, q.args...)
		if err != nil {
			t.Fatal(err)
		}
		lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(lines, "\n")
	}
	const scan = "Seq Scan on messages"
	var recent []string
	for i := 341; i <= 400; i++ {
		recent = append(recent, sessionAt(t, s.Pool, i))
	}
	for name, tc := range map[string]struct {
		f             format.Filters
		conversations []string
	}{
		"start time":             {f: format.Filters{Since: time.Date(2026, 9, 1, 4, 0, 0, 0, time.UTC)}}, // of 6h40m
		"kind and conversations": {f: format.Filters{Kinds: []string{"user"}}, conversations: recent},
	} {
		tx, err := s.Pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		// At this size a list of conversations already keeps to its index.
		if p := plan(tx, tc.f, tc.conversations); tc.conversations == nil && !strings.Contains(p, scan) {
			t.Errorf("%s: the corpus does not tempt the planner:\n%s", name, p)
		}
		if err := boundedSettings(ctx, tx, tc.f, tc.conversations); err != nil {
			t.Fatal(err)
		}
		if p := plan(tx, tc.f, tc.conversations); strings.Contains(p, scan) {
			t.Errorf("%s: a bounded probe scans the table:\n%s", name, p)
		}
		tx.Rollback(ctx)
	}
	// The metadata read of grep has a limit as well, and leaves the setting as
	// it was for the queries after it.
	tx2, err := s.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx2.Rollback(ctx)
	if _, _, err := grepMetadataCandidates(ctx, tx2, format.Filters{Kinds: []string{"user"}}, recent); err != nil {
		t.Fatal(err)
	}
	var on string
	if err := tx2.QueryRow(ctx, `SHOW enable_seqscan`).Scan(&on); err != nil || on != "on" {
		t.Fatalf("enable_seqscan=%s err=%v", on, err)
	}
}
