package adapt_test

import (
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	tarantooladapt "tarantool-operator/operators/tarantool/adapt"
	tdbapi "tarantool-operator/operators/tarantool/api/v1alpha1"
	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	"tarantool-operator/pkg/sdk/platform"
)

func TestAggregateMultiCR_LifecycleFromAnnotations(t *testing.T) {
	t.Parallel()
	product := &tdbapi.TarantoolCluster{
		ObjectMeta: metav1.ObjectMeta{
			Annotations: map[string]string{
				platform.AnnPrimaryUpdateMethod: "switchover",
				platform.AnnPVCRetention:        "delete",
				platform.AnnScaleDownPolicy:     "force",
				platform.AnnPrometheusRule:      "true",
			},
		},
	}
	h := tarantooladapt.AggregateMultiCR(tarantooladapt.MultiCRInput{
		Cluster: &ttv2alpha1.TtCluster{},
		Product: product,
	})
	if h == nil {
		t.Fatal("nil handle")
	}
	if h.Plat.PrimaryUpdateMethod != "switchover" {
		t.Fatalf("primary update: %q", h.Plat.PrimaryUpdateMethod)
	}
	if h.Plat.PVCRetention != "Delete" {
		t.Fatalf("pvc retention: %q", h.Plat.PVCRetention)
	}
	if h.Plat.ScaleDownPolicy != "Force" {
		t.Fatalf("scale down: %q", h.Plat.ScaleDownPolicy)
	}
	if !h.Plat.ManagedServices.PrometheusRule.Enabled {
		t.Fatal("prometheus rule not enabled")
	}
}
