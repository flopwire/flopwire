package ingest

import (
	_ "embed"
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"testing"

	"github.com/flopwire/flopwire/internal/perfguard"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// The query before its lookups were bounded, as an independent oracle.
//
//go:embed testdata/policy_reconcile_baseline.sql
var policyReconcileBaselineSQL string

// Prepared statements move to a cached plan after a few runs.
var planModes = []string{"force_custom_plan", "force_generic_plan"}

// A missed conversation stays visible after its session is restricted, and an
// extra one is hidden or restored by a policy that is not its own. Random
// graphs mix every edge: linked sessions, placed sources, parents by ID and by
// native session, and cycles. Sessions, paths and sources repeat across two
// devices and two agents, so that each filter of the query decides some row.
func TestPolicyReconcileTreeMatchesBaseline(t *testing.T) {
	e := newEnv(t)
	other := uuid.NewString()
	e.exec(`INSERT INTO devices(id,user_id,name,platform,created_at) VALUES($1,$2,'other','darwin',now())`, other, e.userID)
	rng := rand.New(rand.NewSource(1))
	const graphs, sessions, paths = 30, 12, 5
	device := func() string { return []string{e.deviceID, e.deviceID, other}[rng.Intn(3)] }
	agent := func() string { return []string{"claude", "claude", "codex"}[rng.Intn(3)] }
	file := func() string { return []string{"f1", "f2"}[rng.Intn(2)] }
	sizes := map[int]bool{}
	for g := range graphs {
		session := func(i int) string { return fmt.Sprintf("g%d-s%d", g, i) }
		anySession := func() string { return session(rng.Intn(sessions)) }
		path := func() string { return fmt.Sprintf("/g%d/%d", g, rng.Intn(paths)) }
		e.exec(`INSERT INTO session_policy_placements(device_id,agent,session_id,current_mapping_known,evidence_scope,client_mode)
 SELECT d,a,$3::text||n,true,'none','allow' FROM unnest(ARRAY[$1::uuid,$2::uuid]) d, unnest(ARRAY['claude','codex']) a, generate_series(0,$4::int-1) n`, e.deviceID, other, fmt.Sprintf("g%d-s", g), sessions)
		var sources, convs []string
		for range 10 {
			id := uuid.NewString()
			e.exec(`INSERT INTO sources(id,device_id,agent,path,file_id,session_key,storage_kind,parser,first_seen_at) VALUES($1,$2,$3,$4,$5,'','jsonl_append','claude@1',now()) ON CONFLICT DO NOTHING`, id, device(), agent(), path(), file())
			if e.count(`SELECT count(*) FROM sources WHERE id=$1`, id) == 1 {
				sources = append(sources, id)
			}
		}
		for range 2 * sessions {
			var source, parent, native any
			if rng.Intn(3) > 0 {
				source = sources[rng.Intn(len(sources))]
			}
			if len(convs) > 0 && rng.Intn(5) == 0 {
				parent = convs[rng.Intn(len(convs))]
			}
			if rng.Intn(5) == 0 {
				native = anySession() // may be itself or a later one: a cycle
			}
			id := uuid.NewString()
			e.exec(`INSERT INTO conversations(id,agent,session_id,device_id,user_id,cwd,parent_conversation_id,parent_native_session_id,source_id,depth) VALUES($1,$2,$3,$4,$5,'/work',$6,$7,$8,$9) ON CONFLICT DO NOTHING`,
				id, agent(), anySession(), device(), e.userID, parent, native, source, rng.Intn(3))
			if e.count(`SELECT count(*) FROM conversations WHERE id=$1`, id) == 1 {
				convs = append(convs, id)
			}
		}
		for range 6 {
			e.exec(`INSERT INTO source_policy_placements(device_id,agent,session_id,path,file_id,generation) VALUES($1,$2,$3,$4,$5,1) ON CONFLICT DO NOTHING`, device(), agent(), anySession(), path(), file())
		}
		for range 4 {
			e.exec(`INSERT INTO session_policy_links(device_id,agent,session_id,policy_session_id) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, device(), agent(), anySession(), anySession())
		}
		for i := range sessions + 1 { // the last session does not exist
			want := reconcileTree(t, e, "auto", policyReconcileBaselineSQL, session(i))
			sizes[len(want)] = true
			for _, mode := range planModes {
				if got := reconcileTree(t, e, mode, policyReconcileTreeSQL, session(i)); !reflect.DeepEqual(got, want) {
					t.Fatalf("%s, %s: got %d rows, want %d\n%v\n%v", session(i), mode, len(got), len(want), got, want)
				}
			}
		}
	}
	if len(sizes) < 6 || !sizes[0] {
		t.Fatalf("graphs give trees of only %d sizes", len(sizes))
	}
}

// A tree past the limit is refused whole, never decided in part.
func TestPolicyReconcileRefusesTreePastLimit(t *testing.T) {
	e := newEnv(t)
	e.exec(`INSERT INTO conversations(id,agent,session_id,device_id,user_id,parent_native_session_id)
 SELECT md5('c'||n)::uuid,'claude','s'||n,$1,$2,CASE WHEN n>1 THEN 's1' END FROM generate_series(1,4097) n`, e.deviceID, e.userID)
	tx, err := e.pool.Begin(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(e.ctx) }()
	var limit *Error
	if err := reconcileSessionPolicy(e.ctx, tx, serverRules{}, e.userID, e.deviceID, "claude", "s1"); !errors.As(err, &limit) || !policyLimitError(limit) {
		t.Fatalf("a tree of 4097 conversations: %v, want the policy limit", err)
	}
}

func reconcileTree(t *testing.T, e *env, mode, query, session string) [][]any {
	t.Helper()
	tx, err := e.pool.Begin(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(e.ctx) }()
	if _, err := tx.Exec(e.ctx, `SELECT set_config('plan_cache_mode',$1,true)`, mode); err != nil {
		t.Fatal(err)
	}
	rows, err := tx.Query(e.ctx, query, e.deviceID, "claude", session)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) ([]any, error) { return r.Values() })
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Reconciling a session reads the conversations and sources of its own tree,
// however many the device has. It runs for every policy registration. Placements
// are not covered: finding a session's reads all of the device's.
func TestPolicyReconcileScalingConstant(t *testing.T) {
	for _, mode := range planModes {
		t.Run(mode, func(t *testing.T) {
			perfguard.AssertScaling(t, perfguard.Constant, 500, 8, func(_ testing.TB, n int) perfguard.Cost {
				e, counter := perfEnv(t)
				e.exec(`INSERT INTO sources(id,device_id,agent,path,file_id,session_key,storage_kind,parser,first_seen_at)
 SELECT md5('s'||n)::uuid,$1,'claude','/p/'||n,'f','','jsonl_append','claude@1',now() FROM generate_series(1,$2::int) n`, e.deviceID, n+4)
				// Session 1 has a child by ID, one by native session, and a placed source.
				e.exec(`INSERT INTO conversations(id,agent,session_id,device_id,user_id,cwd,source_id,parent_conversation_id,parent_native_session_id)
 SELECT md5('c'||n)::uuid,'claude','s'||n,$1,$2,'/work',md5('s'||n)::uuid,CASE n WHEN 2 THEN md5('c1')::uuid END,CASE n WHEN 3 THEN 's1' END FROM generate_series(1,$3::int) n`, e.deviceID, e.userID, n+4)
				policyStoredLedger(e, e.deviceID, "s1", true, "none", "allow")
				e.exec(`INSERT INTO source_policy_placements(device_id,agent,session_id,path,file_id,generation) VALUES($1,'claude','s1','/p/4','f',1)`, e.deviceID)
				e.exec(`VACUUM ANALYZE`)
				if got := len(reconcileTree(t, e, mode, policyReconcileTreeSQL, "s1")); got != 4 {
					t.Fatalf("the tree has %d conversations, want 4", got)
				}
				cost := perfguard.Measure(t, e.pool, counter, func() {
					tx, err := e.pool.Begin(e.ctx)
					if err != nil {
						t.Fatal(err)
					}
					defer func() { _ = tx.Rollback(e.ctx) }()
					if _, err := tx.Exec(e.ctx, `SELECT set_config('plan_cache_mode',$1,true)`, mode); err != nil {
						t.Fatal(err)
					}
					if err := reconcileSessionPolicy(e.ctx, tx, serverRules{}, e.userID, e.deviceID, "claude", "s1"); err != nil {
						t.Fatal(err)
					}
					if err := tx.Commit(e.ctx); err != nil {
						t.Fatal(err)
					}
				})
				cost.Tables = map[string]perfguard.TableCost{
					"public.conversations": cost.Tables["public.conversations"],
					"public.sources":       cost.Tables["public.sources"],
				}
				return cost
			})
		})
	}
}
