package config

import (
	"testing"

	sdktypes "tarantool-operator/pkg/sdk/types"
)

func TestTopologyFromHierarchy_storageAndRouters(t *testing.T) {
	hier := sdktypes.ConfigHierarchy{
		Groups: map[string]any{
			"storages": map[string]any{
				"replicasets": map[string]any{
					"replicaset-storage-0": map[string]any{
						"instances": map[string]any{"a-0": map[string]any{}, "a-1": map[string]any{}},
					},
					"replicaset-storage-1": map[string]any{
						"instances": map[string]any{"b-0": map[string]any{}},
					},
				},
			},
			"routers": map[string]any{
				"replicasets": map[string]any{
					"replicaset-router-0": map[string]any{
						"instances": map[string]any{"r-0": map[string]any{}},
					},
				},
			},
		},
	}
	st, rt, stOK, rtOK := TopologyFromHierarchy(hier)
	if !stOK || st.ReplicasetCount != 2 || st.ReplicaCount != 2 {
		t.Fatalf("storage: ok=%v %+v", stOK, st)
	}
	if !rtOK || rt.ReplicasetCount != 1 || rt.ReplicaCount != 1 {
		t.Fatalf("routers: ok=%v %+v", rtOK, rt)
	}
	topo, ok := TopologySpecFromHierarchy(hier)
	if !ok || topo.StorageShards != 2 || topo.StorageReplicas != 2 || topo.RouterShards != 1 {
		t.Fatalf("topo: ok=%v %+v", ok, topo)
	}
}

func TestParseConfigHierarchy_AllowsGroupReplicasets(t *testing.T) {
	groups := map[string]any{
		"storages": map[string]any{
			"replicasets": map[string]any{
				"replicaset-storage-0": map[string]any{
					"instances": map[string]any{"demo-storage-0-0": map[string]any{}},
				},
			},
		},
	}
	raw := nativeSubMapRaw(groups)
	hier, err := ParseConfigHierarchy(nil, raw, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := TopologySpecFromHierarchy(hier); !ok {
		t.Fatal("expected topology from groups overlay")
	}
}

// Declaring replicasets for one group says nothing about the other. A cluster
// that lists only its storage shards used to lose its routers: the router
// count came out as zero, the rendered config had a routers group without a
// replicaset, and the new pods refused to start.
func TestTopologySpecFromHierarchy_OneDeclaredGroupKeepsTheDefaultsOfTheOther(t *testing.T) {
	t.Parallel()
	declare := func(group string, replicasets ...string) map[string]any {
		rs := map[string]any{}
		for _, name := range replicasets {
			rs[name] = map[string]any{"instances": map[string]any{name + "-0": map[string]any{}}}
		}
		return map[string]any{group: map[string]any{"replicasets": rs}}
	}
	t.Run("storages only", func(t *testing.T) {
		t.Parallel()
		topo, ok := TopologySpecFromHierarchy(sdktypes.ConfigHierarchy{Groups: declare("storages", "a", "b")})
		if !ok || topo.StorageShards != 2 {
			t.Fatalf("topo = %+v ok=%v", topo, ok)
		}
		if !topo.RouterEnabled || topo.RouterShards != 1 || topo.RouterReplicas != 1 {
			t.Fatalf("routers must stay at one replicaset of one instance, got %+v", topo)
		}
	})
	t.Run("routers only", func(t *testing.T) {
		t.Parallel()
		topo, ok := TopologySpecFromHierarchy(sdktypes.ConfigHierarchy{Groups: declare("routers", "r")})
		if !ok || topo.RouterShards != 1 || !topo.RouterEnabled {
			t.Fatalf("topo = %+v ok=%v", topo, ok)
		}
		if topo.StorageShards != 1 || topo.StorageReplicas != 1 {
			t.Fatalf("storages must stay at one shard of one instance, got %+v", topo)
		}
	})
}
