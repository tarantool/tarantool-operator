package cluster

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

// Merged from handle_cover_test.go
func TestHandle_NilAndInstanceLabels(t *testing.T) {
	t.Parallel()
	var h *Handle
	if h.Name() != "" || h.Namespace() != "" || h.Instance() != "" {
		t.Fatal("nil handle")
	}
	if h.MutatorOrNop() == nil {
		t.Fatal("nop mutator")
	}
	obj := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo", Namespace: "ns",
			Labels: map[string]string{"app.kubernetes.io/instance": "from-label"},
		},
	}
	h2 := &Handle{
		Object: obj,
		Labels: sdktypes.LabelScheme{InstanceKey: "app.kubernetes.io/instance"},
	}
	if h2.Name() != "demo" || h2.Namespace() != "ns" || h2.Instance() != "from-label" {
		t.Fatalf("%s %s %s", h2.Name(), h2.Namespace(), h2.Instance())
	}
}

func TestHandle_CustomMutator(t *testing.T) {
	t.Parallel()
	h := &Handle{Mutator: sdktypes.NopMutator{}}
	if h.MutatorOrNop() == nil {
		t.Fatal("custom mutator")
	}
}

func TestPatchAndSecretHelpers(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	obj := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "ns"}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(obj).Build()
	base, err := DeepCopyForPatch(obj)
	if err != nil || base == nil {
		t.Fatal(err)
	}
	h := &Handle{Object: obj, Labels: sdktypes.LabelScheme{InstanceKey: "app.kubernetes.io/instance"}}
	if err := PatchHandleAnnotation(context.Background(), c, h, "k", "v"); err != nil {
		t.Fatal(err)
	}
	if obj.Annotations["k"] != "v" {
		t.Fatal(obj.Annotations)
	}
	if err := RemoveHandleAnnotation(context.Background(), c, h, "k"); err != nil {
		t.Fatal(err)
	}
	sec := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "demo-ca-certificate-bundle", Namespace: "ns"}, Data: map[string][]byte{"ca-bundle.crt": []byte("x")}}
	if err := c.Create(context.Background(), sec); err != nil {
		t.Fatal(err)
	}
	got, ok, err := GetSecret(context.Background(), c, "ns", sec.Name)
	if err != nil || !ok || got == nil {
		t.Fatalf("%v %v %v", got, ok, err)
	}
	_, ok, err = GetSecret(context.Background(), c, "ns", "missing")
	if err != nil || ok {
		t.Fatal("missing")
	}
	name, present, err := TrustBundlePresent(context.Background(), c, h)
	if err != nil || !present || name == "" {
		t.Fatalf("%q %v %v", name, present, err)
	}
	vols, mounts, env, err := AppendTrustBundle(context.Background(), c, h, "vol", "/m", "ca-bundle.crt", nil, nil, nil)
	if err != nil || len(vols) != 1 || len(mounts) != 1 || len(env) == 0 {
		t.Fatalf("%v %v %v %v", vols, mounts, env, err)
	}
	if h.MutatorOrNop() == nil {
		t.Fatal("mutator")
	}
	h.Product = "x"
	if v, ok := h.Product.(string); !ok || v != "x" {
		t.Fatal(v)
	}
	_ = TrustBundleSecretName(nil)
}
