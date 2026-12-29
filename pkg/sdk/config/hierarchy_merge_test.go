package config

import (
	"context"
	"encoding/json"
	"testing"

	"k8s.io/apimachinery/pkg/runtime"

	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
)

func TestValidateProductNativeConfig_chartGlobalShape(t *testing.T) {
	raw, err := json.Marshal(map[string]any{
		"global": map[string]any{
			"log":   map[string]any{"level": "info"},
			"memtx": map[string]any{"memory": 268435456},
		},
		"groups": map[string]any{
			"storages": map[string]any{
				"replicasets": map[string]any{
					"replicaset-storage-0": map[string]any{
						"instances": map[string]any{"demo-storage-0-0": map[string]any{}},
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	native := &commonv1.NativeConfig{RawExtension: runtime.RawExtension{Raw: raw}}
	if err := ValidateProductNativeConfig(context.Background(), native, "3.2.0"); err != nil {
		t.Fatal(err)
	}
}

func TestParseNativeConfigHierarchy_chartGlobalShape(t *testing.T) {
	raw, err := json.Marshal(map[string]any{
		"global": map[string]any{
			"log":   map[string]any{"level": "info"},
			"memtx": map[string]any{"memory": 268435456},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	hier, err := ParseNativeConfigHierarchy(&runtime.RawExtension{Raw: raw})
	if err != nil {
		t.Fatal(err)
	}
	log, ok := hier.Global["log"].(map[string]any)
	if !ok || log["level"] != "info" {
		t.Fatalf("global.log: %+v", hier.Global)
	}
	if _, ok := hier.Global["global"]; ok {
		t.Fatalf("nested global key must be unwrapped: %+v", hier.Global)
	}
}
