package config

import (
	"testing"

	sdktypes "tarantool-operator/pkg/sdk/types"
)

func TestCollectComputed_topologyAndIproto(t *testing.T) {
	h := fixtureHandle("demo", true, 1, 1, 1, 1)
	hooks := testHooks{bootstrap: true}
	topo := CollectTopology(h, hooks)
	groups, _ := topo["groups"].(map[string]any)
	if groups == nil || groups["storages"] == nil {
		t.Fatalf("topology: %+v", topo)
	}
	iproto := CollectIprotoInstances(h, hooks)
	ig, _ := iproto["groups"].(map[string]any)
	storages, _ := ig["storages"].(map[string]any)
	rs, _ := storages["replicasets"].(map[string]any)
	rs0, _ := rs["replicaset-storage-0"].(map[string]any)
	insts, _ := rs0["instances"].(map[string]any)
	inst, _ := insts["storages-001-0"].(map[string]any)
	if inst["iproto"] == nil {
		t.Fatalf("missing instance iproto: %+v", inst)
	}
}

func TestCollectTopology_skipsUserDeclaredReplicasets(t *testing.T) {
	h := fixtureHandle("demo", true, 1, 1, 1, 1)
	h.Config.Hierarchy.Groups = map[string]any{
		"storages": map[string]any{
			"replicasets": map[string]any{
				"custom-rs": map[string]any{
					"instances": map[string]any{"custom-inst": map[string]any{}},
				},
			},
		},
	}
	topo := CollectTopology(h, testHooks{bootstrap: true})
	groups, _ := topo["groups"].(map[string]any)
	storages, _ := groups["storages"].(map[string]any)
	if rs, _ := storages["replicasets"].(map[string]any); len(rs) > 0 {
		t.Fatalf("operator replicasets must be omitted: %+v", rs)
	}
	if storages["roles_cfg"] == nil {
		t.Fatal("roles_cfg should still be present")
	}
	iproto := CollectIprotoInstances(h, testHooks{bootstrap: true})
	ig, _ := iproto["groups"].(map[string]any)
	storagesIP, _ := ig["storages"].(map[string]any)
	if storagesIP == nil {
		t.Fatal("expected iproto for user-declared storage instances")
	}
	rsIP, _ := storagesIP["replicasets"].(map[string]any)
	custom, _ := rsIP["custom-rs"].(map[string]any)
	insts, _ := custom["instances"].(map[string]any)
	customInst, ok := insts["custom-inst"].(map[string]any)
	if !ok || customInst["iproto"] == nil {
		t.Fatalf("missing iproto on user instance: %+v", insts)
	}
}

var _ sdktypes.ProductHooks = testHooks{}
