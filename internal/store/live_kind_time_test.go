package store

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/flopwire/flopwire/internal/pgtest"
	"github.com/flopwire/flopwire/migrations"
)

// The migration adopts an index built concurrently beforehand, and refuses
// one of the same name that would not serve the search.
func TestLiveKindTimeMigrationAdoption(t *testing.T) {
	const live = ` WHERE NOT superseded AND on_active_path IS NOT FALSE`
	for _, tc := range []struct {
		name, ddl string
		reject    bool
	}{
		{"fresh", "", false},
		{"concurrent prebuild", `CREATE INDEX CONCURRENTLY messages_live_kind_ts_idx ON messages(kind,ts)` + live, false},
		{"no predicate", `CREATE INDEX messages_live_kind_ts_idx ON messages(kind,ts)`, true},
		{"wrong order", `CREATE INDEX messages_live_kind_ts_idx ON messages(ts,kind)` + live, true},
		{"descending", `CREATE INDEX messages_live_kind_ts_idx ON messages(kind,ts DESC)` + live, true},
		{"extra column", `CREATE INDEX messages_live_kind_ts_idx ON messages(kind,ts) INCLUDE(id)` + live, true},
		{"wrong table", `CREATE INDEX messages_live_kind_ts_idx ON conversations(agent,started_at)`, true},
		{"invalid", `CREATE INDEX messages_live_kind_ts_idx ON messages(kind,ts)` + live + `; UPDATE pg_index SET indisvalid=false WHERE indexrelid='messages_live_kind_ts_idx'::regclass`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			pool := newPool(t, pgtest.NewDatabase(t))
			files, err := migrationFiles(migrations.Files)
			if err != nil {
				t.Fatal(err)
			}
			at := slices.IndexFunc(files, func(f migrationFile) bool { return f.name == "023_live_kind_time.sql" })
			if at < 0 {
				t.Fatal("missing migration")
			}
			if err = migrate(ctx, pool, files[:at]); err != nil {
				t.Fatal(err)
			}
			oid := func() (id uint32) {
				t.Helper()
				if err := pool.QueryRow(ctx, `SELECT COALESCE(to_regclass('messages_live_kind_ts_idx')::oid,0)`).Scan(&id); err != nil {
					t.Fatal(err)
				}
				return id
			}
			if tc.ddl != "" {
				if _, err = pool.Exec(ctx, tc.ddl); err != nil {
					t.Fatal(err)
				}
			}
			before := oid()
			err = Migrate(ctx, pool)
			if tc.reject {
				if err == nil || !strings.Contains(err.Error(), "required valid kind and time index") {
					t.Fatalf("expected refusal: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if after := oid(); after == 0 || before != 0 && before != after {
				t.Fatalf("index before=%d after=%d", before, after)
			}
			if err = Migrate(ctx, pool); err != nil {
				t.Fatal(err)
			}
		})
	}
}
