package adapt

import (
	"context"
	"encoding/json"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
	sdkconfig "tarantool-operator/pkg/sdk/config"
)

func TestAggregateMultiCR_ChartConfigValidates(t *testing.T) {
	raw, err := json.Marshal(map[string]any{
		"global": map[string]any{
			"log":         map[string]any{"level": "info"},
			"memtx":       map[string]any{"memory": 268435456},
			"replication": map[string]any{"timeout": 1},
			"sharding":    map[string]any{"bucket_count": 30000},
			"snapshot":    map[string]any{"count": 2, "by": map[string]any{"interval": 3600}},
			"wal":         map[string]any{"mode": "write"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	product := &tarantoolv1alpha1.TarantoolCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "cookbook", Namespace: "cookbook-demo"},
		Spec: tarantoolv1alpha1.TarantoolClusterSpec{
			Image:             commonv1.ImageSpec{Repository: "registry/tarantool-app", Tag: "3.2.0"},
			CredentialsSecret: "cookbook-client-password",
			ConfigStorage:     commonv1.ConfigStorageSpec{File: &commonv1.FileConfigStorageSpec{}},
			Config:            &commonv1.NativeConfig{RawExtension: runtime.RawExtension{Raw: raw}},
		},
	}
	cluster := &ttv2alpha1.TtCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "cookbook", Namespace: "cookbook-demo"},
		Spec: ttv2alpha1.TtClusterSpec{
			CredentialsSecret: "cookbook-client-password",
			ConfigDelivery:    commonv1.ConfigDeliverySpec{Type: "file"},
		},
	}
	storages := []*tarantoolv1alpha1.TarantoolStorage{{
		ObjectMeta: metav1.ObjectMeta{Name: "storages"},
		Spec: tarantoolv1alpha1.TarantoolStorageSpec{
			ClusterRef:      commonv1.ClusterRef{ClusterName: "cookbook"},
			StorageTopology: commonv1.StorageTopology{Replicasets: 1, Replicas: 1},
		},
	}}
	routers := []*tarantoolv1alpha1.TarantoolRouters{{
		ObjectMeta: metav1.ObjectMeta{Name: "routers"},
		Spec: tarantoolv1alpha1.TarantoolRoutersSpec{
			ClusterRef:   commonv1.ClusterRef{ClusterName: "cookbook"},
			RoleTopology: commonv1.RoleTopology{Replicas: 1},
		},
	}}
	h := AggregateMultiCR(MultiCRInput{
		Cluster:  cluster,
		Product:  product,
		Storages: storages,
		Routers:  routers,
	})
	if h == nil {
		t.Fatal("nil handle")
	}
	if err := sdkconfig.ValidateGoconfYAML(context.Background(), h, h.Hooks); err != nil {
		t.Fatalf("ValidateGoconfYAML: %v", err)
	}
}
