package wiring

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
	ttcontroller "tarantool-operator/operators/tt/controller"
)

func TestTtCluster(t *testing.T) {
	w := TtCluster()
	if w.BuildCluster == nil || w.BuildAddons == nil {
		t.Fatal("missing cluster wiring funcs")
	}
	if len(w.ExtraWatches) != 3 {
		t.Fatalf("extra watches: got %d want 3", len(w.ExtraWatches))
	}
}

func TestTtReplicaset(t *testing.T) {
	w := TtReplicaset()
	if w.Build == nil {
		t.Fatal("missing replicaset wiring func")
	}
}

// The scheduled backup, the spaces and the external replication live on the
// TarantoolCluster spec, and the platform pipeline reads them from there. A
// change that does not touch the TtCluster, the groups or a pod must still
// reconcile the TtCluster, or a new backup schedule waits for the next event.
func TestTtCluster_ProductSpecChangeReconcilesTheTtCluster(t *testing.T) {
	t.Parallel()
	var found *ttcontroller.WatchEnqueue
	for _, w := range TtCluster().ExtraWatches {
		if _, ok := w.Object.(*tarantoolv1alpha1.TarantoolCluster); ok {
			found = &w
		}
	}
	if found == nil {
		t.Fatal("the TarantoolCluster is not watched by the TtCluster controller")
	}
	reqs := found.MapFunc(context.Background(), &tarantoolv1alpha1.TarantoolCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "ns"},
	})
	if len(reqs) != 1 || reqs[0].Name != "demo" || reqs[0].Namespace != "ns" {
		t.Fatalf("requests = %v, want the TtCluster of the same name", reqs)
	}
}
