package cluster_test

import (
	"context"
	cluster "tarantool-operator/pkg/sdk/cluster"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

// Merged from patch_cover_test.go
func patchScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(s)
	return s
}

func TestPatchAnnotation_AddAndUpdate(t *testing.T) {
	t.Parallel()
	scheme := patchScheme(t)
	obj := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "ns", Annotations: map[string]string{"keep": "1"}},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(obj).Build()
	ctx := context.Background()
	if err := cluster.PatchAnnotation(ctx, c, obj, "new", "v"); err != nil {
		t.Fatal(err)
	}
	var got corev1.ConfigMap
	if err := c.Get(ctx, client.ObjectKeyFromObject(obj), &got); err != nil {
		t.Fatal(err)
	}
	if got.Annotations["new"] != "v" || got.Annotations["keep"] != "1" {
		t.Fatalf("ann=%v", got.Annotations)
	}
	if err := cluster.PatchAnnotation(ctx, c, &got, "new", "v2"); err != nil {
		t.Fatal(err)
	}
}

func TestPatchHandleAnnotation_NilHandle(t *testing.T) {
	t.Parallel()
	if err := cluster.PatchHandleAnnotation(context.Background(), nil, nil, "k", "v"); err == nil {
		t.Fatal("expected error")
	}
	h := &cluster.Handle{}
	if err := cluster.PatchHandleAnnotation(context.Background(), fake.NewClientBuilder().Build(), h, "k", "v"); err == nil {
		t.Fatal("expected nil object error")
	}
}

func TestRemoveAnnotation_AbsentAndPresent(t *testing.T) {
	t.Parallel()
	scheme := patchScheme(t)
	ctx := context.Background()
	noAnn := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "a", Namespace: "ns"}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(noAnn).Build()
	if err := cluster.RemoveAnnotation(ctx, c, noAnn, "missing"); err != nil {
		t.Fatal(err)
	}
	withAnn := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name: "b", Namespace: "ns",
			Annotations: map[string]string{"drop": "x", "stay": "y"},
		},
	}
	c2 := fake.NewClientBuilder().WithScheme(scheme).WithObjects(withAnn).Build()
	if err := cluster.RemoveAnnotation(ctx, c2, withAnn, "drop"); err != nil {
		t.Fatal(err)
	}
	var got corev1.ConfigMap
	if err := c2.Get(ctx, client.ObjectKey{Name: "b", Namespace: "ns"}, &got); err != nil {
		t.Fatal(err)
	}
	if _, ok := got.Annotations["drop"]; ok || got.Annotations["stay"] != "y" {
		t.Fatalf("ann=%v", got.Annotations)
	}
}

func TestRemoveHandleAnnotation_NilHandle(t *testing.T) {
	t.Parallel()
	if err := cluster.RemoveHandleAnnotation(context.Background(), nil, nil, "k"); err == nil {
		t.Fatal("expected error")
	}
}

func TestPatchHandleAnnotation_RoundTrip(t *testing.T) {
	t.Parallel()
	scheme := patchScheme(t)
	obj := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "ns"}}
	h := &cluster.Handle{Object: obj}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(obj).Build()
	ctx := context.Background()
	if err := cluster.PatchHandleAnnotation(ctx, c, h, "phase", "running"); err != nil {
		t.Fatal(err)
	}
	if err := cluster.RemoveHandleAnnotation(ctx, c, h, "phase"); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.Object.GetAnnotations()["phase"]; ok {
		t.Fatal("annotation should be removed")
	}
}
