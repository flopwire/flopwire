package ingest

import (
	_ "embed"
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
// native session, cycles, other devices and other agents.
func TestPolicyReconcileTreeMatchesBaseline(t *testing.T) {
	e := newEnv(t)
	other := uuid.NewString()
	e.exec(`INSERT INTO devices(id,user_id,name,platform,created_at) VALUES($1,$2,'other','darwin',now())`, other, e.userID)
	rng := rand.New(rand.NewSource(1))
	const graphs, size = 12, 24
	sizes := map[int]bool{}
	for g := range graphs {
		session := func(i int) string { return fmt.Sprintf("g%d-s%d", g, i) }
		var convs []string
		for i := range size {
			device, agent := e.deviceID, "claude"
			if rng.Intn(6) == 0 {
				device = other
			}
			if rng.Intn(8) == 0 {
				agent = "codex"
			}
			var source, parent, native any
			path := fmt.Sprintf("/g%d/%d", g, i)
			if rng.Intn(3) > 0 {
				id := uuid.NewString()
				e.exec(`INSERT INTO sources(id,device_id,agent,path,file_id,session_key,storage_kind,parser,first_seen_at) VALUES($1,$2,$3,$4,'f','','jsonl_append','claude@1',now())`, id, device, agent, path)
				source = id
			}
			if len(convs) > 0 && rng.Intn(4) == 0 {
				parent = convs[rng.Intn(len(convs))]
			}
			if rng.Intn(4) == 0 {
				native = session(rng.Intn(size)) // may be itself or a later one: a cycle
			}
			id := uuid.NewString()
			e.exec(`INSERT INTO conversations(id,agent,session_id,device_id,user_id,cwd,parent_conversation_id,parent_native_session_id,source_id,depth) VALUES($1,$2,$3,$4,$5,'/work',$6,$7,$8,$9)`,
				id, agent, session(i), device, e.userID, parent, native, source, rng.Intn(3))
			convs = append(convs, id)
			if rng.Intn(4) == 0 {
				e.exec(`INSERT INTO source_policy_placements(device_id,agent,session_id,path,file_id,generation) VALUES($1,'claude',$2,$3,'f',1) ON CONFLICT DO NOTHING`, e.deviceID, session(rng.Intn(size)), path)
			}
			if rng.Intn(5) == 0 {
				e.exec(`INSERT INTO session_policy_links(device_id,agent,session_id,policy_session_id) VALUES($1,'claude',$2,$3) ON CONFLICT DO NOTHING`, e.deviceID, session(rng.Intn(size)), session(rng.Intn(size)))
			}
		}
		for i := range size + 1 { // the last session does not exist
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

// Reconciling a session reads its own tree, however many sessions the device
// has. It runs for every policy registration.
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
