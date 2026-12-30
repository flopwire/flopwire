package api_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/flopwire/flopwire/internal/api"
	"github.com/flopwire/flopwire/internal/retrieval/format"
	"github.com/flopwire/flopwire/internal/store"
)

// windowRetrieval records the filters each search and grep reaches it with.
type windowRetrieval struct {
	api.Retrieval
	filters []format.Filters
}

func (b *windowRetrieval) Search(_ context.Context, _ format.SearchQuery, f format.Filters) (*format.Page, error) {
	b.filters = append(b.filters, f)
	return &format.Page{Hits: []format.Hit{}}, nil
}

func (b *windowRetrieval) Grep(_ context.Context, _ format.GrepQuery, f format.Filters) (*format.Page, error) {
	b.filters = append(b.filters, f)
	return &format.Page{Hits: []format.Hit{}}, nil
}

func TestDefaultWindowIsAppliedAndNoted(t *testing.T) {
	s := store.NewMemory()
	b := &windowRetrieval{}
	srv := newServer(t, s, api.Config{Retrieval: b})
	device := postJSON(t, srv.URL+"/v1/devices", map[string]string{"name": "mac", "platform": "darwin"}, bearer(seedAdmin(t, s)))["token"].(string)
	for _, tc := range []struct {
		path     string
		windowed bool
	}{
		{"/v1/search?q=x", true},
		{"/v1/grep?pattern=needle", true},
		{"/v1/search?q=x&since=all", false},
		{"/v1/grep?pattern=needle&since=1970-01-01T00:00:00Z", false},
		{"/v1/search?q=x&session=abc", false},
		{"/v1/grep?pattern=needle&continue=true", false},
	} {
		b.filters = nil
		res := request(t, "GET", srv.URL+tc.path, nil, bearer(device))
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != http.StatusOK || len(b.filters) != 1 {
			t.Fatalf("%s: status %d, %d calls, %v: %s", tc.path, res.StatusCode, len(b.filters), err, body)
		}
		since := b.filters[0].Since
		if got := !since.IsZero(); got != tc.windowed || got && (time.Since(since) < format.DefaultWindow || time.Since(since) > format.DefaultWindow+time.Hour+time.Minute) {
			t.Fatalf("%s: since=%v", tc.path, since)
		}
		if got := strings.Contains(string(body), "since=all"); got != tc.windowed {
			t.Fatalf("%s: note present=%v: %s", tc.path, got, body)
		}
	}
}

type matchingRetrieval struct {
	api.Retrieval
	seen []string
}

func (b *matchingRetrieval) Search(_ context.Context, q format.SearchQuery, _ format.Filters) (*format.Page, error) {
	b.seen = append(b.seen, q.Matching)
	return &format.Page{Hits: []format.Hit{}}, nil
}
func TestSearchMatchingParser(t *testing.T) {
	s := store.NewMemory()
	b := &matchingRetrieval{}
	srv := newServer(t, s, api.Config{Retrieval: b})
	admin := seedAdmin(t, s)
	device := postJSON(t, srv.URL+"/v1/devices", map[string]string{"name": "mac", "platform": "darwin"}, bearer(admin))["token"].(string)
	for _, mode := range []string{"", "auto", "all", "any", "invalid"} {
		res := request(t, "GET", srv.URL+"/v1/search?q=autoreview&matching="+mode, nil, bearer(device))
		status := res.StatusCode
		res.Body.Close()
		want := http.StatusOK
		if mode == "invalid" {
			want = http.StatusBadRequest
		}
		if status != want {
			t.Fatalf("%s: status %d", mode, status)
		}
	}
	if len(b.seen) != 4 || b.seen[0] != "" || b.seen[1] != "auto" || b.seen[2] != "all" || b.seen[3] != "any" {
		t.Fatalf("backend modes: %v", b.seen)
	}
}
