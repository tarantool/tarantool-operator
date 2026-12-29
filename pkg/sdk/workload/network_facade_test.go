package workload

import (
	"context"
	"testing"

	"tarantool-operator/pkg/sdk/network"
	sdktypes "tarantool-operator/pkg/sdk/types"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestReconcileManagedServices_Additional(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := testHandle(withRouter(1, 1, true))
	h.Plat.ManagedServices.Additional = []sdktypes.AdditionalServiceSpec{{
		Name:         "demo-router-lb",
		SelectorType: "router",
		Type:         "LoadBalancer",
		Annotations:  map[string]string{"lb": "1"},
	}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	r := &Reconciler{Client: c, Scheme: scheme}
	if err := r.ReconcileManagedServices(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	var svc corev1.Service
	if err := c.Get(context.Background(), types.NamespacedName{Name: "demo-router-lb", Namespace: "ns"}, &svc); err != nil {
		t.Fatal(err)
	}
	if svc.Annotations[network.AnnotationManagedAdditional] != "true" {
		t.Fatalf("missing managed-additional ann: %v", svc.Annotations)
	}

	h.Plat.ManagedServices.Additional = nil
	if err := r.ReconcileManagedServices(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(context.Background(), types.NamespacedName{Name: "demo-router-lb", Namespace: "ns"}, &svc); !apierrors.IsNotFound(err) {
		t.Fatalf("additional should be deleted: %v", err)
	}
}

func TestReconcileManagedServices_AdditionalStorageDefaultType(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := testHandle()
	h.Plat.ManagedServices.Additional = []sdktypes.AdditionalServiceSpec{{
		Name:         "demo-storage-extra",
		SelectorType: "storage",
		Annotations:  map[string]string{"x": "1"},
	}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	r := &Reconciler{Client: c, Scheme: scheme}
	if err := r.ReconcileManagedServices(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	var svc corev1.Service
	if err := c.Get(context.Background(), types.NamespacedName{Name: "demo-storage-extra", Namespace: "ns"}, &svc); err != nil {
		t.Fatal(err)
	}
	if svc.Spec.Type != corev1.ServiceTypeClusterIP {
		t.Fatalf("type=%s", svc.Spec.Type)
	}
	if svc.Spec.Selector[LabelRole] != RoleStorage {
		t.Fatalf("selector=%v", svc.Spec.Selector)
	}
}
