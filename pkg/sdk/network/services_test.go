package network_test

import (
	"context"
	"errors"
	"fmt"
	network "tarantool-operator/pkg/sdk/network"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"tarantool-operator/pkg/sdk/cluster"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload/meta"
)

// Merged from services_cover_test.go
func netScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(s)
	return s
}

func netHandle() *cluster.Handle {
	obj := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "ns", UID: "uid-1"},
	}
	return &cluster.Handle{
		Object: obj,
		Plat: sdktypes.PlatformSpec{
			Topology: sdktypes.TopologySpec{RouterEnabled: true, RouterShards: 1, RouterReplicas: 1},
			ManagedServices: sdktypes.ManagedServicesSpec{
				Router:  sdktypes.ManagedServiceSpec{Enabled: true},
				Metrics: sdktypes.ManagedServiceSpec{Enabled: true},
			},
		},
		Labels: meta.DefaultLabelScheme(),
	}
}

func TestDeleteOwnedService_NotFoundAndNotOwned(t *testing.T) {
	t.Parallel()
	scheme := netScheme(t)
	h := netHandle()
	c := fake.NewClientBuilder().WithScheme(scheme).Build()
	r := &network.Reconciler{Client: c, Scheme: scheme}
	if err := r.DeleteOwnedService(context.Background(), h, "missing"); err != nil {
		t.Fatal(err)
	}
	foreign := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "demo-access", Namespace: "ns"},
	}
	c2 := fake.NewClientBuilder().WithScheme(scheme).WithObjects(foreign).Build()
	r2 := &network.Reconciler{Client: c2, Scheme: scheme}
	if err := r2.DeleteOwnedService(context.Background(), h, "demo-access"); err != nil {
		t.Fatal(err)
	}
}

func TestReconcileManagedServices_RouterDisabledInTopology(t *testing.T) {
	t.Parallel()
	scheme := netScheme(t)
	h := netHandle()
	h.Plat.Topology.RouterEnabled = false
	h.Plat.ManagedServices.Router.Enabled = true
	trueVal := true
	existing := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo-access", Namespace: "ns",
			OwnerReferences: []metav1.OwnerReference{{
				APIVersion: "v1", Kind: "ConfigMap", Name: "demo", UID: "uid-1", Controller: &trueVal,
			}},
		},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, existing).Build()
	r := &network.Reconciler{Client: c, Scheme: scheme}
	if err := r.ReconcileManagedServices(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(context.Background(), types.NamespacedName{Name: "demo-access", Namespace: "ns"}, &corev1.Service{}); !apierrors.IsNotFound(err) {
		t.Fatalf("access deleted when router off: %v", err)
	}
}

func TestDeleteOrphanAdditionalServices_DefaultLabels(t *testing.T) {
	t.Parallel()
	scheme := netScheme(t)
	h := netHandle()
	h.Labels = sdktypes.LabelScheme{} // force meta.DefaultLabelScheme in deleteOrphan
	trueVal := true
	orphan := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo-extra", Namespace: "ns",
			Labels: meta.BaseLabelsWith(meta.DefaultLabelScheme(), "demo", meta.RoleRouter),
			OwnerReferences: []metav1.OwnerReference{{
				APIVersion: "v1", Kind: "ConfigMap", Name: "demo", UID: "uid-1", Controller: &trueVal,
			}},
			Annotations: map[string]string{network.AnnotationManagedAdditional: "true"},
		},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, orphan).Build()
	r := &network.Reconciler{Client: c, Scheme: scheme}
	if err := r.ReconcileManagedServices(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(context.Background(), types.NamespacedName{Name: "demo-extra", Namespace: "ns"}, &corev1.Service{}); !apierrors.IsNotFound(err) {
		t.Fatalf("orphan deleted: %v", err)
	}
}

func TestEnsureTypedService_ClusterIPReset(t *testing.T) {
	t.Parallel()
	scheme := netScheme(t)
	h := netHandle()
	trueVal := true
	existing := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo-access", Namespace: "ns",
			OwnerReferences: []metav1.OwnerReference{{
				APIVersion: "v1", Kind: "ConfigMap", Name: "demo", UID: "uid-1", Controller: &trueVal,
			}},
		},
		Spec: corev1.ServiceSpec{ClusterIP: corev1.ClusterIPNone, Ports: []corev1.ServicePort{{Port: 3301}}},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, existing).Build()
	r := &network.Reconciler{Client: c, Scheme: scheme}
	h.Plat.ManagedServices.Router.Enabled = true
	if err := r.ReconcileManagedServices(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	var svc corev1.Service
	if err := c.Get(context.Background(), types.NamespacedName{Name: "demo-access", Namespace: "ns"}, &svc); err != nil {
		t.Fatal(err)
	}
	if svc.Spec.ClusterIP == corev1.ClusterIPNone {
		t.Fatal("ClusterIP should be reset from None")
	}
}

func TestReconcileManagedServices_AdditionalAndMetricsDisabled(t *testing.T) {
	t.Parallel()
	scheme := netScheme(t)
	h := netHandle()
	h.Plat.ManagedServices.Metrics.Enabled = false
	h.Plat.ManagedServices.Additional = []sdktypes.AdditionalServiceSpec{{
		Name: "demo-extra", SelectorType: meta.RoleRouter,
	}}
	trueVal := true
	metrics := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo-metrics", Namespace: "ns",
			OwnerReferences: []metav1.OwnerReference{{
				APIVersion: "v1", Kind: "ConfigMap", Name: "demo", UID: "uid-1", Controller: &trueVal,
			}},
		},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, metrics).Build()
	r := &network.Reconciler{Client: c, Scheme: scheme}
	if err := r.ReconcileManagedServices(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(context.Background(), types.NamespacedName{Name: "demo-metrics", Namespace: "ns"}, &corev1.Service{}); !apierrors.IsNotFound(err) {
		t.Fatalf("metrics svc should be deleted: %v", err)
	}
	var extra corev1.Service
	if err := c.Get(context.Background(), types.NamespacedName{Name: "demo-extra", Namespace: "ns"}, &extra); err != nil {
		t.Fatal(err)
	}
}

func TestReconcileManagedServices_RouterAccessError(t *testing.T) {
	t.Parallel()
	scheme := netScheme(t)
	h := netHandle()
	h.Plat.ManagedServices.Router.Enabled = true
	boom := fmt.Errorf("router svc boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).
		WithInterceptorFuncs(interceptor.Funcs{
			Create: func(ctx context.Context, cl client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
				if svc, ok := obj.(*corev1.Service); ok && svc.Name == "demo-access" {
					return boom
				}
				return cl.Create(ctx, obj, opts...)
			},
		}).Build()
	r := &network.Reconciler{Client: c, Scheme: scheme}
	if err := r.ReconcileManagedServices(context.Background(), h); !errors.Is(err, boom) {
		t.Fatalf("err=%v", err)
	}
}

func TestReconcileManagedServices_MetricsCreateError(t *testing.T) {
	t.Parallel()
	scheme := netScheme(t)
	h := netHandle()
	boom := fmt.Errorf("metrics svc boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).
		WithInterceptorFuncs(interceptor.Funcs{
			Create: func(ctx context.Context, cl client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
				if svc, ok := obj.(*corev1.Service); ok && svc.Name == "demo-metrics" {
					return boom
				}
				return cl.Create(ctx, obj, opts...)
			},
		}).Build()
	r := &network.Reconciler{Client: c, Scheme: scheme}
	if err := r.ReconcileManagedServices(context.Background(), h); !errors.Is(err, boom) {
		t.Fatalf("err=%v", err)
	}
}

func TestReconcileManagedServices_StorageAdditionalService(t *testing.T) {
	t.Parallel()
	scheme := netScheme(t)
	h := netHandle()
	h.Plat.ManagedServices.Additional = []sdktypes.AdditionalServiceSpec{{
		Name: "demo-stor-svc", SelectorType: meta.RoleStorage,
	}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	r := &network.Reconciler{Client: c, Scheme: scheme}
	if err := r.ReconcileManagedServices(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	var svc corev1.Service
	if err := c.Get(context.Background(), types.NamespacedName{Name: "demo-stor-svc", Namespace: "ns"}, &svc); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteOrphanAdditionalServices_ListError(t *testing.T) {
	t.Parallel()
	scheme := netScheme(t)
	h := netHandle()
	boom := fmt.Errorf("list svc boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).
		WithInterceptorFuncs(interceptor.Funcs{
			List: func(ctx context.Context, cl client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				if _, ok := list.(*corev1.ServiceList); ok {
					return boom
				}
				return cl.List(ctx, list, opts...)
			},
		}).Build()
	r := &network.Reconciler{Client: c, Scheme: scheme}
	if err := r.ReconcileManagedServices(context.Background(), h); !errors.Is(err, boom) {
		t.Fatalf("err=%v", err)
	}
}

func TestDeleteOwnedService_GetError(t *testing.T) {
	t.Parallel()
	scheme := netScheme(t)
	h := netHandle()
	boom := fmt.Errorf("get svc boom")
	c := fake.NewClientBuilder().WithScheme(scheme).
		WithInterceptorFuncs(interceptor.Funcs{
			Get: func(ctx context.Context, cl client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if _, ok := obj.(*corev1.Service); ok {
					return boom
				}
				return cl.Get(ctx, key, obj, opts...)
			},
		}).Build()
	r := &network.Reconciler{Client: c, Scheme: scheme}
	if err := r.DeleteOwnedService(context.Background(), h, "demo-access"); !errors.Is(err, boom) {
		t.Fatalf("err=%v", err)
	}
}

func testNetHandle() *cluster.Handle {
	obj := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "ns"}}
	return &cluster.Handle{
		Object: obj,
		Plat: sdktypes.PlatformSpec{
			ManagedServices: sdktypes.ManagedServicesSpec{
				RouterHeadless:  sdktypes.ManagedServiceSpec{Enabled: true},
				StorageHeadless: sdktypes.ManagedServiceSpec{Enabled: true},
			},
		},
		Labels: meta.DefaultLabelScheme(),
	}
}

func TestHeadlessTogglesAndAnnotations(t *testing.T) {
	t.Parallel()
	h := testNetHandle()
	if !network.RouterHeadlessEnabled(h) || !network.StorageHeadlessEnabled(h) {
		t.Fatal("default on")
	}
	if network.RouterHeadlessAnnotations(h) != nil || network.StorageHeadlessAnnotations(h) != nil {
		t.Fatal("default anns")
	}
	h.Plat.ManagedServices.RouterHeadless = sdktypes.ManagedServiceSpec{
		Enabled: false, Annotations: map[string]string{"a": "1"},
	}
	h.Plat.ManagedServices.StorageHeadless = sdktypes.ManagedServiceSpec{
		Enabled: false, Annotations: map[string]string{"b": "2"},
	}
	if network.RouterHeadlessEnabled(h) || network.StorageHeadlessEnabled(h) {
		t.Fatal("disabled")
	}
	if network.RouterHeadlessAnnotations(h)["a"] != "1" {
		t.Fatal("router anns")
	}
	if network.StorageHeadlessAnnotations(h)["b"] != "2" {
		t.Fatal("storage anns")
	}
	h.Plat.ManagedServices = sdktypes.ManagedServicesSpec{}
	if network.RouterHeadlessAnnotations(h) != nil || network.StorageHeadlessAnnotations(h) != nil {
		t.Fatal("empty toggles")
	}
}
