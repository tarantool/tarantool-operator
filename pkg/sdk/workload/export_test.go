package workload

import (
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
	"tarantool-operator/operators/tarantool/hooks"
)

func TestExportWrappers(t *testing.T) {
	t.Parallel()
	h := testHandle()
	product := &tarantoolv1alpha1.TarantoolCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "demo"},
		Spec: tarantoolv1alpha1.TarantoolClusterSpec{
			ExternalReplication: &tarantoolv1alpha1.ExternalReplicationSpec{
				Enabled: true, Strategy: tarantoolv1alpha1.ExtReplStrategySideGroup, Endpoints: []string{"r:3301"},
			},
		},
	}
	h.Augmenter = hooks.NewExtReplAugmenterFromProduct(product)
	if h.Augmenter.FingerprintExtra() == "" {
		t.Fatal("augmenter fingerprint")
	}
	if ServiceFQDN("svc", "ns") != "svc.ns.svc.cluster.local." {
		t.Fatal("service fqdn")
	}
}
