package workload

import (
	"context"
	"fmt"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestTrustBundleSecretName_ExistingSecret(t *testing.T) {
	t.Parallel()
	h := testHandle()
	if got := TrustBundleSecretName(h); got != "demo-ca-certificate-bundle" {
		t.Fatalf("default=%s", got)
	}
	h.Plat.TrustBundle.ExistingSecret = "platform-roots"
	if got := TrustBundleSecretName(h); got != "platform-roots" {
		t.Fatalf("byo=%s", got)
	}
}

func TestTrustBundleFingerprintAndAutoReload(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := testHandle()
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	fp, err := TrustBundleFingerprint(context.Background(), c, h)
	if err != nil || fp != "absent" {
		t.Fatalf("absent fp=%q err=%v", fp, err)
	}
	if !TrustBundleAutoReload(h) {
		t.Fatal("default autoReload")
	}
	h.Plat.TrustBundle.AutoReload = false
	if TrustBundleAutoReload(h) {
		t.Fatal("autoReload=false")
	}

	sec := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "demo-ca-certificate-bundle", Namespace: "ns"},
		Data:       map[string][]byte{"ca-bundle.crt": []byte("bundle-v1")},
	}
	h2 := testHandle()
	c = fake.NewClientBuilder().WithScheme(scheme).WithObjects(h2.Object, sec).Build()
	fp1, err := TrustBundleFingerprint(context.Background(), c, h2)
	if err != nil || !strings.HasPrefix(fp1, "demo-ca-certificate-bundle:") {
		t.Fatalf("fp1=%q err=%v", fp1, err)
	}
	sec.Data["ca-bundle.crt"] = []byte("bundle-v2")
	_ = c.Update(context.Background(), sec)
	fp2, err := TrustBundleFingerprint(context.Background(), c, h2)
	if err != nil || fp2 == fp1 {
		t.Fatalf("fp should change: %q vs %q err=%v", fp1, fp2, err)
	}
}

func TestAppendServerTLSAndTrust(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := testHandle()
	h.Plat.TLS.Enabled = true
	tlsSec := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "demo-tls-certificate", Namespace: "ns"},
		Data:       map[string][]byte{"tls.crt": []byte("c"), "tls.key": []byte("k"), "ca.crt": []byte("ca")},
	}
	caSec := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "demo-ca-certificate-bundle", Namespace: "ns"},
		Data:       map[string][]byte{"ca-bundle.crt": []byte("bundle")},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, tlsSec, caSec).Build()

	vols, mounts, err := AppendServerTLS(context.Background(), c, h, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(vols) != 1 || vols[0].Secret == nil || vols[0].Secret.SecretName != "demo-tls-certificate" {
		t.Fatalf("tls vol: %+v", vols)
	}
	if len(mounts) != 1 || mounts[0].MountPath != "/etc/tarantool/tls" {
		t.Fatalf("tls mount: %+v", mounts)
	}

	vols, mounts, env, err := AppendTrustBundle(context.Background(), c, h, vols, mounts, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(vols) != 2 {
		t.Fatalf("vols=%d", len(vols))
	}
	if mounts[1].MountPath != "/etc/pki/ca-trust/extracted/dp" {
		t.Fatalf("trust mount: %+v", mounts[1])
	}
	found := false
	for _, e := range env {
		if e.Name == "SSL_CERT_FILE" && e.Value == "/etc/pki/ca-trust/extracted/dp/ca-bundle.crt" {
			found = true
		}
	}
	if !found {
		t.Fatalf("SSL_CERT_FILE missing: %+v", env)
	}
}

func TestAppendServerTLSExistingSecret(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := testHandle()
	h.Plat.TLS.Enabled = true
	h.Plat.TLS.ExistingSecret = "my-byo-tls"
	byo := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "my-byo-tls", Namespace: "ns"},
		Data:       map[string][]byte{"tls.crt": []byte("c"), "tls.key": []byte("k")},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, byo).Build()

	vols, mounts, err := AppendServerTLS(context.Background(), c, h, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(vols) != 1 || vols[0].Secret.SecretName != "my-byo-tls" {
		t.Fatalf("vols=%+v", vols)
	}
	if len(mounts) != 1 {
		t.Fatalf("mounts=%+v", mounts)
	}

	c2 := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	_, _, err = AppendServerTLS(context.Background(), c2, h, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "tls.existingSecret") {
		t.Fatalf("err=%v", err)
	}
}

func TestAppendServerTLS_GetError(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := testHandle()
	h.Plat.TLS.Enabled = true
	h.Plat.TLS.ExistingSecret = "my-tls"
	boom := fmt.Errorf("get boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).
		WithInterceptorFuncs(interceptor.Funcs{
			Get: func(ctx context.Context, cl client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if _, ok := obj.(*corev1.Secret); ok {
					return boom
				}
				return cl.Get(ctx, key, obj, opts...)
			},
		}).Build()
	_, _, err := AppendServerTLS(context.Background(), c, h, nil, nil)
	if err == nil {
		t.Fatal("expected get error")
	}
}

func TestAppendServerTLS_CustomMountPath(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := testHandle()
	h.Plat.TLS.Enabled = true
	h.Plat.TLS.MountPath = "/custom/tls"
	sec := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "demo-tls-certificate", Namespace: "ns"},
		Data:       map[string][]byte{"tls.crt": []byte("c"), "tls.key": []byte("k")},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, sec).Build()
	_, mounts, err := AppendServerTLS(context.Background(), c, h, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(mounts) != 1 || mounts[0].MountPath != "/custom/tls" {
		t.Fatalf("mounts=%+v", mounts)
	}
	got := &corev1.Secret{}
	if err := c.Get(context.Background(), client.ObjectKey{Namespace: "ns", Name: "demo-tls-certificate"}, got); err != nil {
		t.Fatal(err)
	}
	if string(got.Data["ca.crt"]) != "c" {
		t.Fatalf("expected ca.crt copied from tls.crt, got %q", got.Data["ca.crt"])
	}
}
