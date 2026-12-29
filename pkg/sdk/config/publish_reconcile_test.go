package config

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"tarantool-operator/pkg/sdk/cluster"
	sdktypes "tarantool-operator/pkg/sdk/types"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func publishScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(s)
	return s
}

func clientCredSecret(h *cluster.Handle) *corev1.Secret {
	name := h.Plat.Credentials.ClientSecretName
	key := h.Plat.Credentials.ClientSecretKey
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: h.Namespace()},
		Data:       map[string][]byte{key: []byte("test-pass")},
	}
}

func TestReconcileConfigPublish_FileModeSuccess(t *testing.T) {
	t.Parallel()
	scheme := publishScheme(t)
	h := fixtureHandle("demo", false, 1, 1, 0, 0)
	h.Config.Publish = sdktypes.PublishTarget{Mode: "file"}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, clientCredSecret(h)).Build()
	r := &Reconciler{Client: c, Scheme: scheme}

	if err := r.ReconcileConfigPublish(context.Background(), h, ""); err != nil {
		t.Fatal(err)
	}
}

func TestReconcileConfigPublish_SkipsWhenFingerprintMatches(t *testing.T) {
	t.Parallel()
	scheme := publishScheme(t)
	h := fixtureHandle("demo", false, 1, 1, 0, 0)
	h.Config.Publish = sdktypes.PublishTarget{Mode: "file"}
	h.Object.SetAnnotations(map[string]string{
		AnnotationConfigPublished: ConfigPublishFingerprint(h),
	})
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	r := &Reconciler{Client: c, Scheme: scheme}
	if err := r.ReconcileConfigPublish(context.Background(), h, ""); err != nil {
		t.Fatal(err)
	}
}

func TestReconcileConfigPublish_FileModeAnnotateError(t *testing.T) {
	t.Parallel()
	scheme := publishScheme(t)
	h := fixtureHandle("demo", false, 1, 1, 0, 0)
	h.Config.Publish = sdktypes.PublishTarget{Mode: "file"}
	boom := fmt.Errorf("patch boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).
		WithInterceptorFuncs(interceptor.Funcs{
			Patch: func(ctx context.Context, cl client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
				return boom
			},
		}).Build()
	r := &Reconciler{Client: c, Scheme: scheme}
	if err := r.ReconcileConfigPublish(context.Background(), h, ""); err == nil {
		t.Fatal("expected annotate patch error")
	}
}

func TestReconcileClusterConfig_CreatesConfigMap(t *testing.T) {
	t.Parallel()
	scheme := publishScheme(t)
	h := fixtureHandle("demo", true, 1, 1, 1, 1)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, clientCredSecret(h)).Build()
	r := &Reconciler{Client: c, Scheme: scheme}
	if err := r.ReconcileClusterConfig(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	var cm corev1.ConfigMap
	if err := c.Get(context.Background(), types.NamespacedName{Name: ConfigMapName(h), Namespace: "ns"}, &cm); err != nil {
		t.Fatal(err)
	}
	if cm.Data["config.yml"] == "" {
		t.Fatalf("configmap data=%v", cm.Data)
	}
	if strings.Contains(cm.Data["config.yml"], "test-pass") {
		t.Fatal("ConfigMap must not contain plaintext password")
	}
}

func TestReconcileClusterConfig_ConfigMapCreateError(t *testing.T) {
	t.Parallel()
	scheme := publishScheme(t)
	h := fixtureHandle("demo", true, 1, 1, 1, 1)
	boom := fmt.Errorf("configmap create boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, clientCredSecret(h)).
		WithInterceptorFuncs(interceptor.Funcs{
			Create: func(ctx context.Context, cl client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
				if _, ok := obj.(*corev1.ConfigMap); ok {
					return boom
				}
				return cl.Create(ctx, obj, opts...)
			},
		}).Build()
	r := &Reconciler{Client: c, Scheme: scheme}
	err := r.ReconcileClusterConfig(context.Background(), h)
	if err == nil {
		t.Fatal("expected configmap create error")
	}
	if !errors.Is(err, boom) {
		t.Fatalf("err=%v want wrapped %v", err, boom)
	}
}
