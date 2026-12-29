package multicr

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
	sdkconfig "tarantool-operator/pkg/sdk/config"
)

func testScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := ttv2alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	return scheme
}

func TestMapTtClusterToProduct(t *testing.T) {
	reqs := MapTtClusterToProduct(context.Background(), &ttv2alpha1.TtCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "c1", Namespace: "ns1"},
	})
	if len(reqs) != 1 || reqs[0].Name != "c1" || reqs[0].Namespace != "ns1" {
		t.Fatalf("requests: %+v", reqs)
	}
	if MapTtClusterToProduct(context.Background(), nil) != nil {
		t.Fatal("nil object")
	}
}

func TestMirrorTtClusterStatus(t *testing.T) {
	tt := &ttv2alpha1.TtCluster{
		ObjectMeta: metav1.ObjectMeta{
			Annotations: map[string]string{sdkconfig.AnnotationConfigPublished: "fp-ann"},
		},
		Status: ttv2alpha1.TtClusterStatus{
			Phase:                    "Running",
			Ready:                    true,
			ConfigPublishFingerprint: "fp-status",
			Groups:                   []commonv1.GroupStatus{{Name: "storages"}},
		},
	}
	out := MirrorTtClusterStatus(tt)
	if out.Phase != "Running" || !out.Ready || out.ConfigPublishFingerprint != "fp-status" {
		t.Fatalf("status: %+v", out)
	}
	if len(out.Groups) != 1 || out.Groups[0].Name != "storages" {
		t.Fatalf("groups: %+v", out.Groups)
	}

	tt.Status.ConfigPublishFingerprint = ""
	out = MirrorTtClusterStatus(tt)
	if out.ConfigPublishFingerprint != "fp-ann" {
		t.Fatalf("annotation fallback: %q", out.ConfigPublishFingerprint)
	}
}

func TestGetTtCluster(t *testing.T) {
	ctx := context.Background()
	scheme := testScheme(t)
	c := fake.NewClientBuilder().WithScheme(scheme).Build()

	got, err := GetTtCluster(ctx, c, ctrl.Request{NamespacedName: client.ObjectKey{Name: "missing", Namespace: "ns"}})
	if err != nil || got != nil {
		t.Fatalf("missing: got=%v err=%v", got, err)
	}

	tt := &ttv2alpha1.TtCluster{ObjectMeta: metav1.ObjectMeta{Name: "c1", Namespace: "ns"}}
	c = fake.NewClientBuilder().WithScheme(scheme).WithObjects(tt).Build()
	got, err = GetTtCluster(ctx, c, ctrl.Request{NamespacedName: client.ObjectKey{Name: "c1", Namespace: "ns"}})
	if err != nil || got == nil || got.Name != "c1" {
		t.Fatalf("found: got=%v err=%v", got, err)
	}
}

func TestReconcileFinalizerWith_CleanupRunsBeforeRemoval(t *testing.T) {
	ctx := context.Background()
	const fin = "test.example/finalizer"
	now := metav1.Now()
	newObj := func() *ttv2alpha1.TtCluster {
		return &ttv2alpha1.TtCluster{ObjectMeta: metav1.ObjectMeta{
			Name: "c1", Namespace: "ns1", Finalizers: []string{fin}, DeletionTimestamp: &now,
		}}
	}

	obj := newObj()
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(obj).Build()
	ran := false
	proceed, err := ReconcileFinalizerWith(ctx, c, obj, fin, func(context.Context) error {
		ran = controllerutil.ContainsFinalizer(obj, fin)
		return nil
	})
	if err != nil || proceed || !ran {
		t.Fatalf("proceed=%v err=%v ranWithFinalizer=%v", proceed, err, ran)
	}
	if controllerutil.ContainsFinalizer(obj, fin) {
		t.Fatal("finalizer should be removed after cleanup")
	}

	obj = newObj()
	c = fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(obj).Build()
	_, err = ReconcileFinalizerWith(ctx, c, obj, fin, func(context.Context) error { return context.DeadlineExceeded })
	if err == nil {
		t.Fatal("cleanup error must be returned")
	}
	var live ttv2alpha1.TtCluster
	if err := c.Get(ctx, client.ObjectKeyFromObject(obj), &live); err != nil {
		t.Fatal(err)
	}
	if !controllerutil.ContainsFinalizer(&live, fin) {
		t.Fatal("finalizer must stay when cleanup fails")
	}
}
