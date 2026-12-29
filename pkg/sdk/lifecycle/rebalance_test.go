package lifecycle_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"tarantool-operator/pkg/sdk/cluster"
	lifecycle "tarantool-operator/pkg/sdk/lifecycle"
	sdktypes "tarantool-operator/pkg/sdk/types"
	wl "tarantool-operator/pkg/sdk/workload"
)

func rebalanceHandle(appliedFP string, phase string) *cluster.Handle {
	obj := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo", Namespace: "ns", Generation: 7,
			Annotations: map[string]string{},
		},
	}
	h := &cluster.Handle{
		Object: obj,
		Hooks:  bootHooks{},
		Plat: sdktypes.PlatformSpec{
			Topology: sdktypes.TopologySpec{StorageShards: 1, StorageReplicas: 2},
		},
	}
	fp := wl.TopologyFingerprint(h)
	if appliedFP == "current" {
		appliedFP = fp
	} else if appliedFP == "stale" {
		appliedFP = "old-topology-fp"
	}
	if appliedFP != "" {
		obj.Annotations[lifecycle.AnnotationTopologyApplied] = appliedFP
	}
	if phase != "" {
		obj.Annotations[lifecycle.AnnotationRebalancePhase] = phase
	}
	return h
}

func TestRebalanceManager_TopologyUnchanged(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	h := rebalanceHandle("current", lifecycle.RebalancePhaseIdle)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	res, err := (&lifecycle.RebalanceManager{Client: c, Scheme: scheme}).Reconcile(context.Background(), h, "jobs:1", true)
	if err != nil || res.Needed || res.Phase != lifecycle.RebalancePhaseIdle {
		t.Fatalf("%+v err=%v", res, err)
	}
}

func TestRebalanceManager_RuntimeSuccess(t *testing.T) {
	prev := lifecycle.RebalanceRouterHook()
	t.Cleanup(func() { lifecycle.SetRebalanceRouterHook(prev) })
	lifecycle.SetRebalanceRouterHook(func(ctx context.Context, h *cluster.Handle, c client.Client) error { return nil })

	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	h := rebalanceHandle("stale", "")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	m := &lifecycle.RebalanceManager{Client: c, Scheme: scheme}
	res, err := m.Reconcile(context.Background(), h, "jobs:1", false)
	if err != nil || !res.InProgress || res.Phase != lifecycle.RebalancePhaseWaitingHealthy {
		t.Fatalf("wait healthy: %+v err=%v", res, err)
	}
	res, err = m.Reconcile(context.Background(), h, "jobs:1", true)
	if err != nil || !res.ApplyFP || res.Phase != lifecycle.RebalancePhaseApplied {
		t.Fatalf("applied: %+v err=%v", res, err)
	}
	if err := lifecycle.ApplyRebalanceState(context.Background(), c, h, res); err != nil {
		t.Fatal(err)
	}
	got := h.Object.GetAnnotations()[lifecycle.AnnotationTopologyApplied]
	if got == "" || got == "old-topology-fp" {
		t.Fatalf("fp not patched: %q", got)
	}
}

func TestRebalanceManager_RetryableConnect(t *testing.T) {
	prev := lifecycle.RebalanceRouterHook()
	t.Cleanup(func() { lifecycle.SetRebalanceRouterHook(prev) })
	lifecycle.SetRebalanceRouterHook(func(ctx context.Context, h *cluster.Handle, c client.Client) error {
		return fmt.Errorf("vshard connect router: connection refused")
	})

	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	h := rebalanceHandle("stale", "")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	res, err := (&lifecycle.RebalanceManager{Client: c, Scheme: scheme}).Reconcile(context.Background(), h, "jobs:1", true)
	if err != nil || !res.InProgress || res.Phase != lifecycle.RebalancePhaseRunning {
		t.Fatalf("%+v err=%v", res, err)
	}
}

func TestApplyRebalanceState_NoOp(t *testing.T) {
	t.Parallel()
	h := rebalanceHandle("current", "")
	if err := lifecycle.ApplyRebalanceState(context.Background(), nil, h, lifecycle.RebalanceResult{}); err != nil {
		t.Fatal(err)
	}
}

func TestRebalanceManager_NilManager(t *testing.T) {
	t.Parallel()
	h := rebalanceHandle("stale", "")
	_, err := (*lifecycle.RebalanceManager)(nil).Reconcile(context.Background(), h, "jobs:1", true)
	if err == nil {
		t.Fatal("expected nil manager error")
	}
}

func TestRebalanceManager_BootstrapDisabled(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	h := rebalanceHandle("stale", "")
	h.Hooks = disabledBootHooks{}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	res, err := (&lifecycle.RebalanceManager{Client: c, Scheme: scheme}).Reconcile(context.Background(), h, "jobs:1", true)
	if err != nil || res.Phase != lifecycle.RebalancePhaseIdle {
		t.Fatalf("%+v err=%v", res, err)
	}
}

func TestApplyRebalanceState_PatchesFingerprint(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	h := rebalanceHandle("stale", lifecycle.RebalancePhaseApplied)
	fp := wl.TopologyFingerprint(h)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	rb := lifecycle.RebalanceResult{ApplyFP: true, Fingerprint: fp, Phase: lifecycle.RebalancePhaseIdle}
	if err := lifecycle.ApplyRebalanceState(context.Background(), c, h, rb); err != nil {
		t.Fatal(err)
	}
	if h.Object.GetAnnotations()[lifecycle.AnnotationTopologyApplied] != fp {
		t.Fatalf("ann=%v", h.Object.GetAnnotations())
	}
}

func TestRebalanceManager_TopologyUnchangedWaitingHealthy(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	h := rebalanceHandle("current", lifecycle.RebalancePhaseWaitingHealthy)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	res, err := (&lifecycle.RebalanceManager{Client: c, Scheme: scheme}).Reconcile(context.Background(), h, "jobs:1", false)
	if err != nil || !res.InProgress || res.Phase != lifecycle.RebalancePhaseWaitingHealthy {
		t.Fatalf("%+v err=%v", res, err)
	}
}

func TestRebalanceManager_InitialTopologyApplyFP(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	h := rebalanceHandle("", "")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	res, err := (&lifecycle.RebalanceManager{Client: c, Scheme: scheme}).Reconcile(context.Background(), h, "jobs:1", true)
	if err != nil || !res.ApplyFP || res.Phase != lifecycle.RebalancePhaseIdle {
		t.Fatalf("%+v err=%v", res, err)
	}
}

func TestApplyRebalanceState_PhasePatchError(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	h := rebalanceHandle("stale", lifecycle.RebalancePhaseApplied)
	fp := wl.TopologyFingerprint(h)
	boom := fmt.Errorf("phase patch boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).
		WithInterceptorFuncs(interceptor.Funcs{
			Patch: func(ctx context.Context, cl client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
				if cm, ok := obj.(*corev1.ConfigMap); ok {
					if cm.Annotations != nil && cm.Annotations[lifecycle.AnnotationRebalancePhase] != "" {
						return boom
					}
				}
				return cl.Patch(ctx, obj, patch, opts...)
			},
		}).Build()
	rb := lifecycle.RebalanceResult{ApplyFP: true, Fingerprint: fp, Phase: lifecycle.RebalancePhaseIdle}
	if err := lifecycle.ApplyRebalanceState(context.Background(), c, h, rb); !errors.Is(err, boom) {
		t.Fatalf("err=%v", err)
	}
}

func TestRebalanceManager_FatalError(t *testing.T) {
	prev := lifecycle.RebalanceRouterHook()
	t.Cleanup(func() { lifecycle.SetRebalanceRouterHook(prev) })
	lifecycle.SetRebalanceRouterHook(func(ctx context.Context, h *cluster.Handle, c client.Client) error {
		return fmt.Errorf("vshard rebalance rejected")
	})

	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	h := rebalanceHandle("stale", "")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	_, err := (&lifecycle.RebalanceManager{Client: c, Scheme: scheme}).Reconcile(context.Background(), h, "jobs:1", true)
	if err == nil || !strings.Contains(err.Error(), "rebalance rejected") {
		t.Fatalf("err=%v", err)
	}
}

type disabledBootHooks struct{}

func (disabledBootHooks) RolesCfg() map[string]any              { return nil }
func (disabledBootHooks) ExtraUsers() []sdktypes.CredentialUser { return nil }
func (disabledBootHooks) ShardingRoles(string) []string         { return nil }
func (disabledBootHooks) BootstrapEnabled() bool                { return false }
func (disabledBootHooks) ProductConfigDefaults() map[string]any { return nil }
func (disabledBootHooks) ConfigFingerprintExtra() string        { return "" }
