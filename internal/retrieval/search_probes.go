package retrieval

import (
	"context"
	"fmt"
	"math/bits"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/flopwire/flopwire/internal/retrieval/format"
	"github.com/jackc/pgx/v5"
)

// searchTermRows bounds the messages one term pass reads. In a scope with
// more matches the pass still answers for common terms: it has counted enough
// of them. The others keep one capped index probe each.
const searchTermRows = 20000

// searchTermMax is how many words and phrases a pass can tell apart.
const searchTermMax = 62

// searchTerms holds which words and phrases of a query each matching message
// in scope has: the number of messages per combination. It answers every
// probe of PlanSearch's relaxation from one read of the scope, instead of one
// index scan and heap visit per word.
type searchTerms struct {
	bit    map[string]int // a word, or a phrase in double quotes
	counts map[uint64]int
	part   bool // the scope holds more matches than the pass read
}

// searchBounded reports a scope that a start time or a session bounds. Such a
// scope is worth reading once; all history keeps the capped probes, which
// stop early.
func searchBounded(f format.Filters) bool { return !f.Since.IsZero() || f.Session != "" }

// searchConversations resolves the conversations that f selects by anything
// but time, as grep does, for a search with a start time or kinds: its queries
// read messages first (query.source), and the ids let them read only those
// conversations' messages. nil means that f selects none, or more than
// grepConvCap; an empty list means that none pass.
func (s *Store) searchConversations(ctx context.Context, deadline time.Time, f format.Filters) (ids []string, err error) {
	selected := f
	selected.Since = time.Time{}
	if f.Since.IsZero() && len(f.Kinds) == 0 || !grepNarrows(selected) {
		return nil, nil
	}
	err = s.read(ctx, time.Until(deadline), func(tx pgx.Tx) error {
		var complete bool
		ids, complete, err = grepConversations(ctx, tx, f)
		if err == nil && complete && ids == nil {
			ids = []string{}
		}
		return err
	})
	return ids, err
}

// searchFilters is hitFilters within conversations, unless that is nil.
func searchFilters(q *query, f format.Filters, conversations []string) error {
	if conversations != nil {
		q.inConversations(conversations)
	}
	return hitFilters(q, f)
}

// searchTermKeys lists the terms of match, or nil when a pass cannot stand in
// for its probes because it has too many terms.
func searchTermKeys(match format.SearchMatch) []string {
	if len(match.Words) == 0 || len(match.Words)+len(match.Phrases) > searchTermMax {
		return nil
	}
	var keys []string
	for _, w := range match.Words {
		if !slices.Contains(keys, w) {
			keys = append(keys, w)
		}
	}
	for _, p := range match.Phrases {
		if key := `"` + p + `"`; !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	return keys
}

// loadSearchTerms reads the messages in f's scope that hold any word of
// match. It returns nil when the pass cannot answer the probes.
func loadSearchTerms(ctx context.Context, tx pgx.Tx, match format.SearchMatch, f format.Filters, conversations []string) (*searchTerms, error) {
	keys := searchTermKeys(match)
	if keys == nil {
		return nil, nil
	}
	single := make([]string, len(keys))
	for i, key := range keys {
		single[i] = format.SearchMatch{Words: []string{key}}.WebQuery()
		if strings.HasPrefix(key, `"`) {
			single[i] = format.SearchMatch{Phrases: []string{strings.Trim(key, `"`)}}.WebQuery()
		}
	}
	// The text parser drops some terms whole: punctuation, a tag such as
	// <div>, an entity. A query with other words ignores such a term, but
	// alone it matches nothing, so its bit would never be set.
	var dropped bool
	if err := tx.QueryRow(ctx, `SELECT bool_or(numnode(websearch_to_tsquery('simple',term))=0) FROM unnest($1::text[]) term`, single).Scan(&dropped); err != nil || dropped {
		return nil, err
	}
	q := &query{}
	q.where("m.tsv @@ websearch_to_tsquery('simple'," + q.arg(format.SearchMatch{Words: match.Words, Any: true}.WebQuery()) + ")")
	if err := searchFilters(q, f, conversations); err != nil {
		return nil, err
	}
	t := &searchTerms{bit: map[string]int{}, counts: map[uint64]int{}}
	var mask []string
	for i, key := range keys {
		t.bit[key] = i
		mask = append(mask, fmt.Sprintf("CASE WHEN tsv @@ websearch_to_tsquery('simple',%s) THEN %d::bigint ELSE 0 END", q.arg(single[i]), uint64(1)<<i))
	}
	// Concatenation reads a stored vector once for all its terms; each @@ on
	// the column itself would decompress it again.
	rows, err := tx.Query(ctx, `SELECT `+strings.Join(mask, "+")+` AS mask,count(*)::int FROM (SELECT m.tsv||''::tsvector AS tsv FROM `+q.source()+` WHERE `+q.sql()+
		` LIMIT `+strconv.Itoa(searchTermRows+1)+`) matches GROUP BY 1`, q.args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	total := 0
	for rows.Next() {
		var m int64
		var n int
		if err := rows.Scan(&m, &n); err != nil {
			return nil, err
		}
		t.counts[uint64(m)] = n
		total += n
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	t.part = total > searchTermRows
	return t, nil
}

// count is how many messages hold every word and phrase of match, at most
// limit. ok is false when the pass did not cover match, or read only part of
// the scope and met fewer than limit there.
func (t *searchTerms) count(match format.SearchMatch, limit int) (n int, ok bool) {
	if t == nil || match.Raw != "" || match.Any || len(match.Words) == 0 {
		return 0, false
	}
	var want uint64
	for _, w := range match.Words {
		b, known := t.bit[w]
		if !known {
			return 0, false
		}
		want |= 1 << b
	}
	for _, p := range match.Phrases {
		b, known := t.bit[`"`+p+`"`]
		if !known {
			return 0, false
		}
		want |= 1 << b
	}
	for mask, k := range t.counts {
		if bits.OnesCount64(mask&want) == bits.OnesCount64(want) {
			n += k
		}
	}
	return min(n, limit), !t.part || n >= limit
}

// searchProbe counts the messages a lexical strategy matches, at most limit,
// for format.PlanSearch. The strict query and the first relaxed probe, which
// holds every remaining term, run as they are: often one of them ends the
// planning at its first match. After that a bounded scope is read once. A
// relaxed query that parses to the strict one, which matched nothing, does not
// run again.
func (s *Store) searchProbe(deadline time.Time, f format.Filters, conversations []string) func(context.Context, format.SearchMatch, int) (int, error) {
	var terms *searchTerms
	var strict string             // the strict query, once it matched nothing
	var every *format.SearchMatch // the first relaxed probe: all terms
	tried := false
	return func(ctx context.Context, m format.SearchMatch, limit int) (n int, err error) {
		err = s.read(ctx, time.Until(deadline), func(tx pgx.Tx) error {
			if err := boundedSettings(ctx, tx, f, conversations); err != nil {
				return err
			}
			switch {
			case m.Raw != "":
			case every == nil:
				every = &m
				var same bool
				if err := tx.QueryRow(ctx, `SELECT websearch_to_tsquery('simple',$1)=websearch_to_tsquery('simple',$2)`, strict, m.WebQuery()).Scan(&same); err != nil {
					return err
				}
				if same && strict != "" && len(m.Words) > 0 {
					return nil
				}
			case !tried && searchBounded(f):
				tried = true
				if terms, err = loadSearchTerms(ctx, tx, *every, f, conversations); err != nil {
					return err
				}
			}
			var ok bool
			if n, ok = terms.count(m, limit); ok {
				return nil
			}
			q := &query{}
			searchConditions(q, m)
			if err := searchFilters(q, f, conversations); err != nil {
				return err
			}
			err := tx.QueryRow(ctx, `SELECT count(*) FROM (SELECT m.id FROM `+q.source()+` WHERE `+q.sql()+` LIMIT `+strconv.Itoa(limit)+`) matches`, q.args...).Scan(&n)
			if err == nil && n == 0 && m.Raw != "" {
				strict = m.WebQuery()
			}
			return err
		})
		return n, err
	}
}
