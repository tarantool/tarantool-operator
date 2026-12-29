package controller

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
	"tarantool-operator/pkg/sdk/platform"
)

func liveTarantoolCluster(name string, ann map[string]string) *tarantoolv1alpha1.TarantoolCluster {
	return &tarantoolv1alpha1.TarantoolCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name: name, Namespace: testNS, UID: types.UID("uid-" + name),
			Annotations: ann,
			Finalizers:  []string{tarantoolClusterFinalizer},
		},
	}
}

func pauseClient(t *testing.T, objs ...client.Object) client.Client {
	t.Helper()
	return fake.NewClientBuilder().WithScheme(deleteTestScheme(t)).
		WithStatusSubresource(&tarantoolv1alpha1.TarantoolCluster{}, &ttv2alpha1.TtCluster{}).
		WithObjects(objs...).Build()
}

func reconcileCluster(t *testing.T, c client.Client, name string) {
	t.Helper()
	r := &TarantoolClusterReconciler{Client: c, Scheme: c.Scheme()}
	if _, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNS, Name: name}}); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
}

func getTt(t *testing.T, c client.Client, name string) *ttv2alpha1.TtCluster {
	t.Helper()
	var tt ttv2alpha1.TtCluster
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: testNS, Name: name}, &tt); err != nil {
		t.Fatal(err)
	}
	return &tt
}

func TestTarantoolCluster_PauseAnnotationReachesTtClusterAndStatus(t *testing.T) {
	t.Parallel()
	c := pauseClient(t, liveTarantoolCluster("demo", map[string]string{platform.AnnReconciliationLoop: "disabled"}))
	reconcileCluster(t, c, "demo")

	if got := getTt(t, c, "demo").Annotations[platform.AnnReconciliationLoop]; got != "disabled" {
		t.Fatalf("TtCluster pause annotation = %q", got)
	}
	var tdb tarantoolv1alpha1.TarantoolCluster
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: testNS, Name: "demo"}, &tdb); err != nil {
		t.Fatal(err)
	}
	if tdb.Status.Phase != tarantoolv1alpha1.PhaseReconcilePaused {
		t.Fatalf("phase = %q, want %q", tdb.Status.Phase, tarantoolv1alpha1.PhaseReconcilePaused)
	}
	if tdb.Status.Ready {
		t.Fatal("a paused cluster must not report Ready")
	}
}

func TestTarantoolCluster_ResumeRemovesPauseFromTtCluster(t *testing.T) {
	t.Parallel()
	tdb := liveTarantoolCluster("demo", map[string]string{platform.AnnReconciliationLoop: "disabled"})
	c := pauseClient(t, tdb)
	reconcileCluster(t, c, "demo")

	var cur tarantoolv1alpha1.TarantoolCluster
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: testNS, Name: "demo"}, &cur); err != nil {
		t.Fatal(err)
	}
	cur.Annotations = nil
	if err := c.Update(context.Background(), &cur); err != nil {
		t.Fatal(err)
	}
	reconcileCluster(t, c, "demo")

	if _, ok := getTt(t, c, "demo").Annotations[platform.AnnReconciliationLoop]; ok {
		t.Fatal("pause annotation must be removed from the TtCluster on resume")
	}
}

func TestTarantoolCluster_PausedStillHandlesDeletion(t *testing.T) {
	t.Parallel()
	d := deletingTarantoolCluster("demo", map[string]string{platform.AnnReconciliationLoop: "disabled"})
	c := pauseClient(t, d, rsControlledPVC("data-demo-s-0-0", "demo"))
	reconcileCluster(t, c, "demo")
	if hasFinalizer(t, c, "demo") {
		t.Fatal("a paused cluster must still release its finalizer on delete")
	}
	if refs := pvcOwnerRefs(t, c, "data-demo-s-0-0"); len(refs) != 0 {
		t.Fatalf("retention must still run on delete: %+v", refs)
	}
}

func TestTarantoolCluster_MirrorsTtClusterFailure(t *testing.T) {
	t.Parallel()
	tdb := liveTarantoolCluster("demo", nil)
	c := pauseClient(t, tdb)
	reconcileCluster(t, c, "demo")

	tt := getTt(t, c, "demo")
	tt.Status.Failure = &commonv1.FailureStatus{
		Reason: "WorkloadFailed", Message: "boom", Fix: "look", ObjectKind: "Pod", ObjectName: "s-0-0",
	}
	if err := c.Status().Update(context.Background(), tt); err != nil {
		t.Fatal(err)
	}
	reconcileCluster(t, c, "demo")

	var got tarantoolv1alpha1.TarantoolCluster
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: testNS, Name: "demo"}, &got); err != nil {
		t.Fatal(err)
	}
	if got.Status.Failure == nil || got.Status.Failure.Reason != "WorkloadFailed" || got.Status.Failure.ObjectName != "s-0-0" {
		t.Fatalf("failure = %+v", got.Status.Failure)
	}

	tt = getTt(t, c, "demo")
	tt.Status.Failure = nil
	if err := c.Status().Update(context.Background(), tt); err != nil {
		t.Fatal(err)
	}
	reconcileCluster(t, c, "demo")
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: testNS, Name: "demo"}, &got); err != nil {
		t.Fatal(err)
	}
	if got.Status.Failure != nil {
		t.Fatalf("failure must clear with the TtCluster: %+v", got.Status.Failure)
	}
}
