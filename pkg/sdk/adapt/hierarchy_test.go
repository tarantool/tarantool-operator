package adapt

import (
	"encoding/json"
	"testing"

	"k8s.io/apimachinery/pkg/runtime"
	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

func TestMergeClusterHierarchy_GlobalAndGroups(t *testing.T) {
	t.Parallel()
	raw, err := json.Marshal(map[string]any{
		"global": map[string]any{"log": map[string]any{"level": "info"}},
		"groups": map[string]any{
			"storages": map[string]any{"memtx": map[string]any{"memory": 128}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := &sdktypes.ConfigDesire{}
	MergeClusterHierarchy(cfg, ClusterHierarchyInput{
		Config: &commonv1.NativeConfig{RawExtension: runtime.RawExtension{Raw: raw}},
	})
	log, ok := cfg.Hierarchy.Global["log"].(map[string]any)
	if !ok || log["level"] != "info" {
		t.Fatalf("global: %+v", cfg.Hierarchy.Global)
	}
	g, ok := cfg.Hierarchy.Groups["storages"].(map[string]any)
	if !ok {
		t.Fatalf("groups: %+v", cfg.Hierarchy.Groups)
	}
	memtx, ok := g["memtx"].(map[string]any)
	if !ok || memtx["memory"] == nil {
		t.Fatalf("group memtx: %+v", g)
	}
}

func TestMergeReplicasetHierarchy_InstanceOverlay(t *testing.T) {
	t.Parallel()
	rsRaw, err := json.Marshal(map[string]any{
		"global": map[string]any{"replication": map[string]any{"timeout": 1.0}},
	})
	if err != nil {
		t.Fatal(err)
	}
	instRaw, err := json.Marshal(map[string]any{
		"global": map[string]any{"read_only": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := &sdktypes.ConfigDesire{}
	MergeReplicasetHierarchy(cfg, []ReplicasetHierarchyInput{{
		Name:   "demo-storage",
		Config: &commonv1.NativeConfig{RawExtension: runtime.RawExtension{Raw: rsRaw}},
		InstanceConfigs: map[string]commonv1.NativeConfig{
			"demo-storage-0-0": {RawExtension: runtime.RawExtension{Raw: instRaw}},
		},
	}})
	if cfg.Hierarchy.Replicasets["demo-storage"] == nil {
		t.Fatal("missing replicaset hierarchy")
	}
	inst, ok := cfg.Hierarchy.Instances["demo-storage/demo-storage-0-0"].(map[string]any)
	if !ok || inst["read_only"] != true {
		t.Fatalf("instance overlay: %+v", cfg.Hierarchy.Instances)
	}
}
