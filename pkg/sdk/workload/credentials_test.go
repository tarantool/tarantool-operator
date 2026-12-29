package workload

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestReconcileCredentialsFromSecretRef(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := testHandle()
	h.Plat.Credentials.ClientUser = "app"
	h.Plat.Credentials.ClientSecretName = "platform-user"
	h.Plat.Credentials.ClientSecretKey = "password"
	src := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "platform-user", Namespace: "ns"},
		Data:       map[string][]byte{"password": []byte("s3cret")},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, src).Build()
	r := &Reconciler{Client: c, Scheme: scheme}
	if err := r.ReconcileCredentials(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	var got corev1.Secret
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "ns", Name: "demo-tarantool-credentials"}, &got); err != nil {
		t.Fatal(err)
	}
	if string(got.Data["username"]) != "app" || string(got.Data["password"]) != "s3cret" {
		t.Fatalf("data=%v", got.Data)
	}
	if string(got.Data["routerUri"]) != "app:s3cret@routers-001-0.routers-001.ns.svc.cluster.local:3301" {
		t.Fatalf("routerUri=%s", got.Data["routerUri"])
	}
}

func TestReconcileCredentialsRequiresSecretRef(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := testHandle()
	h.Plat.Credentials.ClientUser = "app"
	h.Plat.Credentials.ClientSecretName = ""
	h.Plat.Credentials.ClientSecretKey = ""
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	r := &Reconciler{Client: c, Scheme: scheme}
	if err := r.ReconcileCredentials(context.Background(), h); err == nil {
		t.Fatal("expected error without passwordSecretRef")
	}
}
