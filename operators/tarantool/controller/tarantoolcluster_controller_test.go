package controller

import (
	"context"
	"fmt"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	"tarantool-operator/pkg/sdk/platform"
	"tarantool-operator/pkg/sdk/workload/meta"
)

const testNS = "ns"

func deleteTestScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	if err := tarantoolv1alpha1.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	if err := ttv2alpha1.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	return s
}

func deletingTarantoolCluster(name string, ann map[string]string) *tarantoolv1alpha1.TarantoolCluster {
	now := metav1.Now()
	return &tarantoolv1alpha1.TarantoolCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name: name, Namespace: testNS,
			Annotations:       ann,
			Finalizers:        []string{tarantoolClusterFinalizer},
			DeletionTimestamp: &now,
		},
	}
}

// rsControlledPVC is a PVC controlled by a TtReplicaset, as in production.
func rsControlledPVC(name, instance string) *corev1.PersistentVolumeClaim {
	yes := true
	return &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name: name, Namespace: testNS,
			Labels: meta.BaseLabels(instance, meta.RoleStorage),
			OwnerReferences: []metav1.OwnerReference{{
				APIVersion: ttv2alpha1.GroupVersion.String(), Kind: "TtReplicaset",
				Name: "s-0", UID: types.UID("uid-rs"), Controller: &yes, BlockOwnerDeletion: &yes,
			}},
		},
	}
}

func reconcileDelete(t *testing.T, c client.Client, name string) error {
	t.Helper()
	r := &TarantoolClusterReconciler{Client: c, Scheme: c.Scheme()}
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNS, Name: name}})
	return err
}

func hasFinalizer(t *testing.T, c client.Client, name string) bool {
	t.Helper()
	var got tarantoolv1alpha1.TarantoolCluster
	err := c.Get(context.Background(), types.NamespacedName{Namespace: testNS, Name: name}, &got)
	if err != nil {
		// The fake client drops an object once the last finalizer is gone.
		return false
	}
	return controllerutil.ContainsFinalizer(&got, tarantoolClusterFinalizer)
}

func pvcOwnerRefs(t *testing.T, c client.Client, name string) []metav1.OwnerReference {
	t.Helper()
	var got corev1.PersistentVolumeClaim
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: testNS, Name: name}, &got); err != nil {
		t.Fatal(err)
	}
	return got.OwnerReferences
}

func TestTarantoolClusterDelete_RetainStripsPVCOwnerRefs(t *testing.T) {
	t.Parallel()
	for name, ann := range map[string]map[string]string{
		"annotation absent": nil,
		"explicit retain":   {platform.AnnPVCRetention: "retain"},
		"unknown value":     {platform.AnnPVCRetention: "keep-it"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := fake.NewClientBuilder().WithScheme(deleteTestScheme(t)).WithObjects(
				deletingTarantoolCluster("demo", ann),
				rsControlledPVC("data-demo-s-0-0", "demo"),
				rsControlledPVC("wal-demo-s-0-0", "demo"),
				rsControlledPVC("data-other-s-0-0", "other"),
			).Build()

			if err := reconcileDelete(t, c, "demo"); err != nil {
				t.Fatal(err)
			}
			for _, n := range []string{"data-demo-s-0-0", "wal-demo-s-0-0"} {
				if refs := pvcOwnerRefs(t, c, n); len(refs) != 0 {
					t.Fatalf("%s keeps owner references: %+v", n, refs)
				}
			}
			if refs := pvcOwnerRefs(t, c, "data-other-s-0-0"); len(refs) != 1 {
				t.Fatalf("PVC of another cluster was touched: %+v", refs)
			}
			if hasFinalizer(t, c, "demo") {
				t.Fatal("finalizer must be removed after retention")
			}
		})
	}
}

func TestTarantoolClusterDelete_PolicyDeleteKeepsPVCOwnerRefs(t *testing.T) {
	t.Parallel()
	c := fake.NewClientBuilder().WithScheme(deleteTestScheme(t)).WithObjects(
		deletingTarantoolCluster("demo", map[string]string{platform.AnnPVCRetention: "delete"}),
		rsControlledPVC("data-demo-s-0-0", "demo"),
	).Build()

	if err := reconcileDelete(t, c, "demo"); err != nil {
		t.Fatal(err)
	}
	if refs := pvcOwnerRefs(t, c, "data-demo-s-0-0"); len(refs) != 1 {
		t.Fatalf("policy Delete must leave owner references: %+v", refs)
	}
	if hasFinalizer(t, c, "demo") {
		t.Fatal("finalizer must be removed")
	}
}

func TestTarantoolClusterDelete_PatchErrorKeepsFinalizer(t *testing.T) {
	t.Parallel()
	c := fake.NewClientBuilder().WithScheme(deleteTestScheme(t)).WithObjects(
		deletingTarantoolCluster("demo", nil),
		rsControlledPVC("data-demo-s-0-0", "demo"),
	).WithInterceptorFuncs(interceptor.Funcs{
		Patch: func(ctx context.Context, cl client.WithWatch, o client.Object, p client.Patch, opts ...client.PatchOption) error {
			if _, ok := o.(*corev1.PersistentVolumeClaim); ok {
				return fmt.Errorf("patch pvc boom")
			}
			return cl.Patch(ctx, o, p, opts...)
		},
	}).Build()

	if err := reconcileDelete(t, c, "demo"); err == nil {
		t.Fatal("expected the PVC patch error to be returned")
	}
	if !hasFinalizer(t, c, "demo") {
		t.Fatal("finalizer must stay so the next reconcile retries")
	}
}

func TestTarantoolClusterDelete_ListErrorKeepsFinalizer(t *testing.T) {
	t.Parallel()
	c := fake.NewClientBuilder().WithScheme(deleteTestScheme(t)).WithObjects(
		deletingTarantoolCluster("demo", nil),
		rsControlledPVC("data-demo-s-0-0", "demo"),
	).WithInterceptorFuncs(interceptor.Funcs{
		List: func(ctx context.Context, cl client.WithWatch, l client.ObjectList, opts ...client.ListOption) error {
			if _, ok := l.(*corev1.PersistentVolumeClaimList); ok {
				return fmt.Errorf("list pvc boom")
			}
			return cl.List(ctx, l, opts...)
		},
	}).Build()

	if err := reconcileDelete(t, c, "demo"); err == nil {
		t.Fatal("expected the PVC list error to be returned")
	}
	if !hasFinalizer(t, c, "demo") {
		t.Fatal("finalizer must stay so the next reconcile retries")
	}
}
