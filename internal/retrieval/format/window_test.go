package format

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestApplyDefaultWindow(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	late := now.Add(59 * time.Minute)
	chosen := now.Add(-100 * 24 * time.Hour)
	for _, tc := range []struct {
		name  string
		f     Filters
		since time.Time
		note  bool
	}{
		{"no dates", Filters{Kinds: []string{"user"}, Repo: "x"}, now.Add(-DefaultWindow), true},
		{"since", Filters{Since: chosen}, chosen, false},
		{"until only", Filters{Until: chosen}, time.Time{}, false},
		{"session", Filters{Session: "abc"}, time.Time{}, false},
		{"oldest first", Filters{Sort: SortOldest}, time.Time{}, false},
		{"all history", Filters{Since: AllHistory}, time.Time{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			note := ApplyDefaultWindow(&tc.f, late)
			if !tc.f.Since.Equal(tc.since) || (note != "") != tc.note {
				t.Fatalf("since=%v note=%q", tc.f.Since, note)
			}
			if tc.note && (!strings.Contains(note, "14 days") || !strings.Contains(note, "since=all")) {
				t.Fatalf("the note does not name the window and the way out: %q", note)
			}
		})
	}
}

// "all" survives the trip to a server, as a time every server version parses.
func TestAllHistoryTravels(t *testing.T) {
	at, err := ParseTime("all", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	v := Filters{Since: at}.Values()
	if v.Get("since") != "1970-01-01T00:00:00Z" {
		t.Fatalf("since=%q", v.Get("since"))
	}
	f, err := ParseFilters(v)
	if err != nil || !f.Since.Equal(AllHistory) {
		t.Fatalf("since=%v err=%v", f.Since, err)
	}
	if f.OpenSince(); !f.Since.IsZero() {
		t.Fatalf("since=%v is a bound", f.Since)
	}
	if _, err := ParseFilters(url.Values{"until": {"all"}}); err == nil {
		t.Fatal("until=all was accepted; it would match nothing")
	}
}
