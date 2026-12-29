package config

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"tarantool-operator/pkg/sdk/cluster"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload/meta"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func bootstrapHandle(name string) *cluster.Handle {
	obj := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name: name, Namespace: "ns", UID: "uid-1", Generation: 3,
			Labels: map[string]string{meta.InstanceKey: name},
		},
	}
	return &cluster.Handle{
		Object: obj,
		Labels: meta.DefaultLabelScheme(),
		Plat: sdktypes.PlatformSpec{
			Topology: sdktypes.TopologySpec{
				StorageShards: 1, StorageReplicas: 1,
			},
			Credentials: sdktypes.CredentialsRuntime{
				ClientUser: "client", ClientSecretName: "cred", ClientSecretKey: "password",
			},
		},
		Config: sdktypes.ConfigDesire{BootstrapEnabled: true},
	}
}

func bootstrapScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	return scheme
}

func boolPtr(v bool) *bool { return &v }

func TestReconcileBootstrap_AlreadyDone(t *testing.T) {
	t.Parallel()
	h := bootstrapHandle("demo")
	fp := TopologyFingerprint(h)
	h.Object.SetAnnotations(map[string]string{AnnotationBootstrapDone: fp})
	c := fake.NewClientBuilder().WithScheme(bootstrapScheme(t)).WithObjects(h.Object).Build()
	r := &Reconciler{Client: c, Scheme: bootstrapScheme(t)}
	inProgress, err := r.ReconcileBootstrap(context.Background(), h, "img:tt")
	if err != nil || inProgress {
		t.Fatalf("inProgress=%v err=%v", inProgress, err)
	}
}

func TestReconcileBootstrap_SuccessAnnotates(t *testing.T) {
	prev := bootstrapRouter
	t.Cleanup(func() { bootstrapRouter = prev })
	bootstrapRouter = func(ctx context.Context, h *cluster.Handle, c client.Client) error { return nil }

	h := bootstrapHandle("demo")
	scheme := bootstrapScheme(t)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	r := &Reconciler{Client: c, Scheme: scheme}
	inProgress, err := r.ReconcileBootstrap(context.Background(), h, "img:tt")
	if err != nil || inProgress {
		t.Fatalf("inProgress=%v err=%v", inProgress, err)
	}
	if h.Object.GetAnnotations()[AnnotationBootstrapDone] != TopologyFingerprint(h) {
		t.Fatalf("ann=%v", h.Object.GetAnnotations())
	}
}

func TestReconcileBootstrap_RetryableConnect(t *testing.T) {
	prev := bootstrapRouter
	t.Cleanup(func() { bootstrapRouter = prev })
	bootstrapRouter = func(ctx context.Context, h *cluster.Handle, c client.Client) error {
		return fmt.Errorf("vshard connect router: connection refused")
	}

	h := bootstrapHandle("demo")
	scheme := bootstrapScheme(t)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	r := &Reconciler{Client: c, Scheme: scheme}
	inProgress, err := r.ReconcileBootstrap(context.Background(), h, "img:tt")
	if err != nil || !inProgress {
		t.Fatalf("inProgress=%v err=%v", inProgress, err)
	}
}

func TestReconcileBootstrap_FatalError(t *testing.T) {
	prev := bootstrapRouter
	t.Cleanup(func() { bootstrapRouter = prev })
	bootstrapRouter = func(ctx context.Context, h *cluster.Handle, c client.Client) error {
		return fmt.Errorf("vshard bootstrap rejected")
	}

	h := bootstrapHandle("demo")
	scheme := bootstrapScheme(t)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	r := &Reconciler{Client: c, Scheme: scheme}
	_, err := r.ReconcileBootstrap(context.Background(), h, "img:tt")
	if err == nil {
		t.Fatal("expected bootstrap error")
	}
}

func TestReconcileBootstrap_AnnotatePatchError(t *testing.T) {
	prev := bootstrapRouter
	t.Cleanup(func() { bootstrapRouter = prev })
	bootstrapRouter = func(ctx context.Context, h *cluster.Handle, c client.Client) error { return nil }

	h := bootstrapHandle("demo")
	scheme := bootstrapScheme(t)
	boom := fmt.Errorf("patch boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).
		WithInterceptorFuncs(interceptor.Funcs{
			Patch: func(ctx context.Context, cl client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
				return boom
			},
		}).Build()
	r := &Reconciler{Client: c, Scheme: scheme}
	if _, err := r.ReconcileBootstrap(context.Background(), h, "jobs:1"); !errors.Is(err, boom) {
		t.Fatalf("err=%v", err)
	}
}

func TestIsBootstrapRetryable(t *testing.T) {
	t.Parallel()
	if !isBootstrapRetryable(fmt.Errorf("dial tcp: connection refused")) {
		t.Fatal("connect errors should retry")
	}
	// The router reloads its config after a topology change. For a moment
	// vshard.router has no bootstrap function, and the cluster is healthy.
	if !isBootstrapRetryable(fmt.Errorf("vshard bootstrap: eval:3: attempt to call field 'bootstrap' (a nil value)")) {
		t.Fatal("a router that is still configuring must be retried")
	}
	if isBootstrapRetryable(fmt.Errorf("permission denied")) {
		t.Fatal("fatal errors should not retry")
	}
}
