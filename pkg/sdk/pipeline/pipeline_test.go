package pipeline

import (
	"context"
	"errors"
	"fmt"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"tarantool-operator/pkg/sdk/backup"
	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/config"
	"tarantool-operator/pkg/sdk/lifecycle"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload"
	"tarantool-operator/pkg/sdk/workload/meta"
)

type nopHooks struct{}

func (nopHooks) RolesCfg() map[string]any              { return nil }
func (nopHooks) ExtraUsers() []sdktypes.CredentialUser { return nil }
func (nopHooks) ShardingRoles(string) []string         { return nil }
func (nopHooks) BootstrapEnabled() bool                { return false }
func (nopHooks) ProductConfigDefaults() map[string]any { return nil }
func (nopHooks) ConfigFingerprintExtra() string        { return "" }

type sink struct{ failed string }

func (s *sink) SetProgressing(string, string, int32, int32) error { return nil }
func (s *sink) SetFailed(reason, msg string, _ ...sdktypes.ObjectRef) error {
	s.failed = reason + ":" + msg
	return nil
}
func (s *sink) SetReady(string, int32, int32) error { return nil }
func (s *sink) Annotate(string, string) error       { return nil }

type addon struct{ called bool }

func (a *addon) ReconcileAddons(context.Context, sdktypes.ClusterObject, sdktypes.PlatformSpec) (ctrl.Result, error) {
	a.called = true
	return ctrl.Result{}, nil
}

func testHandle() *cluster.Handle {
	obj := &unstructured.Unstructured{}
	obj.SetName("x")
	obj.SetNamespace("ns")
	obj.SetGroupVersionKind(metav1.SchemeGroupVersion.WithKind("ConfigMap"))
	return &cluster.Handle{Object: obj, Hooks: nopHooks{}}
}

func TestReconcile_RequiresHooksAndSink(t *testing.T) {
	scheme := runtime.NewScheme()
	c := fake.NewClientBuilder().WithScheme(scheme).Build()
	h := testHandle()
	h.Hooks = nil

	r := &Reconciler{Options: sdktypes.PipelineOptions{Client: c}}
	if _, err := r.Reconcile(context.Background(), h); err == nil {
		t.Fatal("expected hooks error")
	}
	r.Options.Hooks = nopHooks{}
	if _, err := r.Reconcile(context.Background(), h); err == nil {
		t.Fatal("expected sink error")
	}
}

func TestReconcile_RunsAddons(t *testing.T) {
	scheme := runtime.NewScheme()
	c := fake.NewClientBuilder().WithScheme(scheme).Build()
	h := testHandle()
	a := &addon{}
	s := &sink{}
	r := &Reconciler{Options: sdktypes.PipelineOptions{
		Client: c,
		Hooks:  nopHooks{},
		Sink:   s,
		Addons: a,
		Labels: sdktypes.LabelScheme{AppNameKey: "app.kubernetes.io/name", AppNameVal: "x", InstanceKey: "app.kubernetes.io/instance"},
	}}
	if _, err := r.Reconcile(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	if !a.called {
		t.Fatal("addon not called")
	}
}

func TestReconcileObject(t *testing.T) {
	scheme := runtime.NewScheme()
	c := fake.NewClientBuilder().WithScheme(scheme).Build()
	obj := &unstructured.Unstructured{}
	obj.SetName("x")
	obj.SetNamespace("ns")
	obj.SetGroupVersionKind(metav1.SchemeGroupVersion.WithKind("ConfigMap"))
	r := &Reconciler{Options: sdktypes.PipelineOptions{
		Client: c, Hooks: nopHooks{}, Sink: &sink{},
		Labels: sdktypes.LabelScheme{AppNameKey: "a", AppNameVal: "b", InstanceKey: "i"},
	}}
	h := &cluster.Handle{
		Object: obj,
		Plat:   sdktypes.PlatformSpec{},
		Hooks:  r.Options.Hooks,
		Labels: r.Options.Labels,
	}
	if _, err := r.Reconcile(context.Background(), h); err != nil {
		t.Fatal(err)
	}
}

type coverHooks struct {
	bootstrap bool
}

func (coverHooks) RolesCfg() map[string]any              { return nil }
func (coverHooks) ExtraUsers() []sdktypes.CredentialUser { return nil }
func (coverHooks) ShardingRoles(string) []string         { return nil }
func (h coverHooks) BootstrapEnabled() bool              { return h.bootstrap }
func (coverHooks) ProductConfigDefaults() map[string]any { return nil }
func (coverHooks) ConfigFingerprintExtra() string        { return "" }

type coverSink struct {
	progressing string
	failed      string
	ready       string
	readyPods   int32
	desiredPods int32
}

func (s *coverSink) SetProgressing(reason, msg string, rp, dp int32) error {
	s.progressing = reason + "|" + msg
	s.readyPods = rp
	s.desiredPods = dp
	return nil
}
func (s *coverSink) SetFailed(reason, msg string, _ ...sdktypes.ObjectRef) error {
	s.failed = reason + "|" + msg
	return nil
}
func (s *coverSink) SetReady(msg string, _, _ int32) error {
	s.ready = msg
	return nil
}
func (s *coverSink) Annotate(string, string) error { return nil }

type stubEnsurer struct {
	fail       bool
	incomplete bool
}

func (s stubEnsurer) ReconcileAll(context.Context, *cluster.Handle) error {
	if s.fail {
		return errors.New("workload boom")
	}
	return nil
}
func (s stubEnsurer) IsWorkloadsIncomplete() bool { return s.incomplete }

func coverOwner(name, ns string) *corev1.ConfigMap {
	return &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name: name, Namespace: ns, UID: "uid-1", Generation: 3,
			Labels: map[string]string{meta.InstanceKey: name},
		},
	}
}

func coverHandle(bootstrap bool) *cluster.Handle {
	obj := coverOwner("demo", "ns")
	return &cluster.Handle{
		Object: obj,
		Hooks:  coverHooks{bootstrap: bootstrap},
		Labels: meta.DefaultLabelScheme(),
		Plat: sdktypes.PlatformSpec{
			Topology: sdktypes.TopologySpec{
				StorageShards: 1, StorageReplicas: 1,
				RouterEnabled: true, RouterShards: 1, RouterReplicas: 1,
			},
			RouterEnabled: true,
			Images:        sdktypes.ImagesSpec{App: "app:1", Jobs: "jobs:1"},
			Credentials: sdktypes.CredentialsRuntime{
				ClientUser: "client", ClientSecretName: "demo-tarantool-credentials", ClientSecretKey: "password", // #nosec G101 -- test fixture
			},
		},
	}
}

func coverCredentialsSecret() *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "demo-tarantool-credentials", Namespace: "ns"},        // #nosec G101 -- test fixture
		Data:       map[string][]byte{"username": []byte("client"), "password": []byte("secret")}, // #nosec G101 -- test fixture
	}
}

func coverScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(s)
	_ = batchv1.AddToScheme(s)
	return s
}

func TestPrepareOptions_ValidationAndDefaults(t *testing.T) {
	t.Parallel()
	h := coverHandle(false)
	s := &coverSink{}
	r := &Reconciler{Options: sdktypes.PipelineOptions{Client: fake.NewClientBuilder().Build(), Sink: s}}
	if _, err := (*Reconciler)(nil).prepareOptions(h); err == nil {
		t.Fatal("nil reconciler")
	}
	if _, err := r.prepareOptions(nil); err == nil {
		t.Fatal("nil handle")
	}
	h.Hooks = nil
	r.Options.Hooks = nil
	if _, err := r.prepareOptions(h); err == nil {
		t.Fatal("hooks required")
	}
	r.Options.Hooks = coverHooks{}
	r.Options.Sink = nil
	if _, err := r.prepareOptions(h); err == nil {
		t.Fatal("sink required")
	}
	r.Options.Sink = s
	h.Mutator = nil
	opt, err := r.prepareOptions(h)
	if err != nil {
		t.Fatal(err)
	}
	if opt.Mutator == nil || h.Hooks == nil || h.Mutator == nil {
		t.Fatal("defaults not applied")
	}
}

func TestReconcileRecoveryGates_PVCAndBounce(t *testing.T) {
	t.Parallel()
	scheme := coverScheme(t)
	h := coverHandle(false)
	h.Plat.PodRecoveryEnabled = true
	h.Object.SetAnnotations(map[string]string{meta.AnnotationPVCReplace: "data-demo-storage-0-0"})
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo-storage-0-0", Namespace: "ns",
			Labels: meta.BaseLabels("demo", meta.RoleStorage),
		},
		Spec: corev1.PodSpec{Volumes: []corev1.Volume{{
			Name: "data",
			VolumeSource: corev1.VolumeSource{
				PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "data-demo-storage-0-0"},
			},
		}}},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, pod).Build()
	wr := &workload.Reconciler{Client: c, Scheme: scheme}
	step, err := reconcileRecoveryGates(context.Background(), wr, h)
	if err != nil || !step.InProgress || step.Reason != reasonRecovery {
		t.Fatalf("pvc gate: step=%+v err=%v", step, err)
	}

	h.Object.SetAnnotations(nil)
	failed := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo-storage-0-0", Namespace: "ns",
			Labels: meta.BaseLabels("demo", meta.RoleStorage),
		},
		Status: corev1.PodStatus{Phase: corev1.PodFailed},
	}
	c2 := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, failed).Build()
	wr2 := &workload.Reconciler{Client: c2, Scheme: scheme}
	step, err = reconcileRecoveryGates(context.Background(), wr2, h)
	if err != nil || !step.InProgress {
		t.Fatalf("bounce gate: step=%+v err=%v", step, err)
	}
	if _, err := reconcileRecoveryGates(context.Background(), nil, h); err != nil {
		t.Fatal(err)
	}
}

func TestReconcileConfig_RestoreAndBootstrap(t *testing.T) {
	t.Parallel()
	scheme := coverScheme(t)
	h := coverHandle(true)
	h.Ops.Restore.Enabled = true
	h.Ops.Restore.Archive = "s3://b/k"
	opt := sdktypes.PipelineOptions{
		Client: fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build(),
		Scheme: scheme,
	}
	wr := &workload.Reconciler{Client: opt.Client, Scheme: scheme}
	opt.Workloads = &workload.ClusterEnsurer{Reconciler: wr}
	step, err := reconcileConfig(context.Background(), opt, h, "jobs:1")
	if err != nil || !step.InProgress || step.Reason != "Restoring" {
		t.Fatalf("restore defer: step=%+v err=%v", step, err)
	}

	h.Ops.Restore.Enabled = false
	h.Config.BootstrapEnabled = true
	h.Config.Publish = sdktypes.PublishTarget{Mode: "file"}
	h.Object.SetAnnotations(map[string]string{
		config.AnnotationConfigPublished: config.ConfigPublishFingerprint(h),
	})
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, coverCredentialsSecret()).Build()
	opt.Client = c
	wr.Client = c
	step, err = reconcileConfig(context.Background(), opt, h, "jobs:1")
	if err != nil || !step.InProgress || step.Reason != "Bootstrapping" {
		t.Fatalf("bootstrap: step=%+v err=%v", step, err)
	}
}

func TestReconcileWorkloadsPhase_GatesAndIncomplete(t *testing.T) {
	t.Parallel()
	scheme := coverScheme(t)
	h := coverHandle(false)
	s := &coverSink{}
	opt := sdktypes.PipelineOptions{
		Client: fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build(),
		Scheme: scheme,
		Sink:   s,
		Hooks:  coverHooks{},
	}
	h.Plat.PodRecoveryEnabled = true
	failed := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo-storage-0-0", Namespace: "ns",
			Labels: meta.BaseLabels("demo", meta.RoleStorage),
		},
		Status: corev1.PodStatus{Phase: corev1.PodFailed},
	}
	opt.Client = fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, failed).Build()
	wr := &workload.Reconciler{Client: opt.Client, Scheme: scheme, MaxPodDeletesPerReconcile: 1}
	opt.Workloads = &workload.ClusterEnsurer{Reconciler: wr}
	_, res, done, err := reconcileWorkloadsPhase(context.Background(), opt, h)
	if err != nil || !done || !res.Requeue {
		t.Fatalf("recovery requeue: res=%+v done=%v err=%v", res, done, err)
	}

	opt.Workloads = stubEnsurer{incomplete: true}
	_, res, done, err = reconcileWorkloadsPhase(context.Background(), opt, h)
	if err != nil || !done || !res.Requeue || s.progressing == "" {
		t.Fatalf("incomplete: res=%+v done=%v sink=%q err=%v", res, done, s.progressing, err)
	}

	opt.Workloads = stubEnsurer{fail: true}
	_, _, done, err = reconcileWorkloadsPhase(context.Background(), opt, h)
	if err == nil || !done || s.failed == "" {
		t.Fatalf("fail: done=%v sink=%q err=%v", done, s.failed, err)
	}

	opt.Workloads = struct{}{}
	_, _, done, err = reconcileWorkloadsPhase(context.Background(), opt, h)
	if err == nil || done {
		t.Fatalf("bad ensurer: done=%v err=%v", done, err)
	}
}

func TestReconcileConfigPostPhase_Progressing(t *testing.T) {
	t.Parallel()
	scheme := coverScheme(t)
	h := coverHandle(true)
	h.Ops.Restore.Enabled = true
	h.Ops.Restore.Archive = "s3://x"
	s := &coverSink{}
	opt := sdktypes.PipelineOptions{
		Client: fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build(),
		Scheme: scheme,
		Sink:   s,
		Hooks:  coverHooks{bootstrap: true},
	}
	wr := &workload.Reconciler{Client: opt.Client, Scheme: scheme}
	opt.Workloads = &workload.ClusterEnsurer{Reconciler: wr}
	res, done, err := reconcileConfigPostPhase(context.Background(), opt, h, "jobs:1", wr)
	if err != nil || !done || res.Requeue != true {
		t.Fatalf("config in progress: res=%+v done=%v err=%v", res, done, err)
	}
}

func TestReconcilePost_UpgradeInProgress(t *testing.T) {
	t.Parallel()
	scheme := coverScheme(t)
	h := coverHandle(false)
	trueVal := true
	owner := []metav1.OwnerReference{{APIVersion: "v1", Kind: "ConfigMap", Name: "demo", UID: "uid-1", Controller: &trueVal}}
	stale := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo-storage-0-0", Namespace: "ns", OwnerReferences: owner,
			Labels: meta.BaseLabels("demo", meta.RoleStorage),
		},
		Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "tarantool", Image: "old:1"}}},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, stale).Build()
	s := &coverSink{}
	opt := sdktypes.PipelineOptions{
		Client: c, Scheme: scheme, Sink: s,
		Workloads: &workload.ClusterEnsurer{Reconciler: &workload.Reconciler{Client: c, Scheme: scheme}},
	}
	h.Plat.Images.App = "new:2"
	opt.Workloads = nil
	step, err := reconcilePost(context.Background(), opt, h, "jobs:1", true)
	if err != nil || !step.InProgress || step.Reason != "Upgrading" {
		t.Fatalf("upgrade: step=%+v err=%v", step, err)
	}
}

func TestReconcileAddonsPhase_ErrorAndRequeue(t *testing.T) {
	t.Parallel()
	h := coverHandle(false)
	s := &coverSink{}
	opt := sdktypes.PipelineOptions{Sink: s, Addons: addonErr{}}
	res, done, err := reconcileAddonsPhase(context.Background(), opt, h)
	if err == nil || !done {
		t.Fatalf("addon err: res=%+v done=%v err=%v", res, done, err)
	}
	opt.Addons = addonRequeue{}
	res, done, err = reconcileAddonsPhase(context.Background(), opt, h)
	if err != nil || !done || res.RequeueAfter == 0 {
		t.Fatalf("requeue: res=%+v done=%v err=%v", res, done, err)
	}
}

type addonErr struct{}

func (addonErr) ReconcileAddons(context.Context, sdktypes.ClusterObject, sdktypes.PlatformSpec) (ctrl.Result, error) {
	return ctrl.Result{}, errors.New("addon boom")
}

type addonRequeue struct{}

func (addonRequeue) ReconcileAddons(context.Context, sdktypes.ClusterObject, sdktypes.PlatformSpec) (ctrl.Result, error) {
	return ctrl.Result{RequeueAfter: 5}, nil
}

func TestJobsImageAndRequeueHelpers(t *testing.T) {
	t.Parallel()
	h := coverHandle(false)
	if jobsImage(sdktypes.PipelineOptions{JobsImage: "  x  "}, h) != "x" {
		t.Fatal("trim opt")
	}
	if jobsImage(sdktypes.PipelineOptions{}, h) != "jobs:1" {
		t.Fatal("plat fallback")
	}
	opt := sdktypes.PipelineOptions{Sink: &coverSink{}}
	setProgressingSink(opt, "A", "B")
	setFailedSink(opt, "C", "D")
	if requeueResult(ctrl.Result{}).Requeue != true {
		t.Fatal("requeue")
	}
	if requeueAfterPost(postStep{InProgress: true}, ctrl.Result{}).Requeue != true {
		t.Fatal("post requeue")
	}
	if requeueAfterPost(postStep{}, ctrl.Result{RequeueAfter: 5}).RequeueAfter != 5 {
		t.Fatal("post passthrough")
	}
}

func TestReconcileRestoreEarlyPhase_Paths(t *testing.T) {
	t.Parallel()
	h := coverHandle(false)
	s := &coverSink{}
	opt := sdktypes.PipelineOptions{Sink: s}
	res, done, err := reconcileRestoreEarlyPhase(context.Background(), opt, h, "jobs:1")
	if err != nil || done || !res.IsZero() {
		t.Fatalf("no scheme: res=%+v done=%v err=%v", res, done, err)
	}

	scheme := coverScheme(t)
	h.Ops.Restore.Enabled = true
	h.Ops.Restore.Archive = "s3://bucket/key"
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	opt = sdktypes.PipelineOptions{Client: c, Scheme: scheme, Sink: s}
	res, done, err = reconcileRestoreEarlyPhase(context.Background(), opt, h, "jobs:1")
	if err != nil || done {
		t.Fatalf("scaffold pending: res=%+v done=%v err=%v", res, done, err)
	}
	h.Object.SetAnnotations(map[string]string{backup.AnnotationRestoreDone: backup.RestoreFingerprint(h)})
	res, done, err = reconcileRestoreEarlyPhase(context.Background(), opt, h, "jobs:1")
	if err != nil || done {
		t.Fatalf("restore done: res=%+v done=%v err=%v", res, done, err)
	}
}

func TestObserveReady(t *testing.T) {
	t.Parallel()
	opt := sdktypes.PipelineOptions{Client: fake.NewClientBuilder().Build()}
	if _, _, _, err := observeReady(context.Background(), opt, nil); err == nil {
		t.Fatal("expected observe error on nil handle")
	}
}

func TestReconcilePost_RebalanceInProgress(t *testing.T) {
	t.Parallel()
	scheme := coverScheme(t)
	h := coverHandle(true)
	h.Object.SetAnnotations(map[string]string{
		lifecycle.AnnotationTopologyApplied: "stale-fp",
	})
	trueVal := true
	owner := []metav1.OwnerReference{{APIVersion: "v1", Kind: "ConfigMap", Name: "demo", UID: "uid-1", Controller: &trueVal}}
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo-storage-0-0", Namespace: "ns", OwnerReferences: owner,
			Labels: meta.BaseLabels("demo", meta.RoleStorage),
		},
		Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "tarantool", Image: "app:1"}}},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, pod, coverCredentialsSecret()).Build()
	opt := sdktypes.PipelineOptions{Client: c, Scheme: scheme, Sink: &coverSink{}, DisableUpgrade: true}
	step, err := reconcilePost(context.Background(), opt, h, "jobs:1", false)
	if err != nil || !step.InProgress || step.Reason != "Rebalancing" {
		t.Fatalf("rebalance: step=%+v err=%v", step, err)
	}
}

func TestReconcilePost_DiscoverInProgress(t *testing.T) {
	t.Parallel()
	scheme := coverScheme(t)
	h := coverHandle(false)
	trueVal := true
	owner := []metav1.OwnerReference{{APIVersion: "v1", Kind: "ConfigMap", Name: "demo", UID: "uid-1", Controller: &trueVal}}
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo-storage-0-0", Namespace: "ns", OwnerReferences: owner,
			Labels: meta.BaseLabels("demo", meta.RoleStorage),
		},
		Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "tarantool", Image: "app:1"}}},
	}
	secret := coverCredentialsSecret()
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, pod, secret).Build()
	opt := sdktypes.PipelineOptions{
		Client: c, Scheme: scheme, Sink: &coverSink{},
		DisableUpgrade: true, DisableRebalance: true,
	}
	step, err := reconcilePost(context.Background(), opt, h, "jobs:1", true)
	if err != nil || !step.InProgress || step.Reason != "DiscoveringPrimaries" {
		t.Fatalf("discover: step=%+v err=%v", step, err)
	}
}

func TestPrepareOptions_UsesHandleHooks(t *testing.T) {
	t.Parallel()
	h := coverHandle(true)
	r := &Reconciler{Options: sdktypes.PipelineOptions{
		Client: fake.NewClientBuilder().Build(),
		Sink:   &coverSink{},
	}}
	opt, err := r.prepareOptions(h)
	if err != nil || opt.Hooks == nil {
		t.Fatalf("opt=%+v err=%v", opt, err)
	}
}

func TestPrepareOptions_MissingClient(t *testing.T) {
	t.Parallel()
	h := coverHandle(true)
	r := &Reconciler{Options: sdktypes.PipelineOptions{Sink: &coverSink{}, Hooks: coverHooks{}}}
	if _, err := r.prepareOptions(h); err == nil {
		t.Fatal("expected client error")
	}
}

func TestReconcileWorkloadsPhase_RecoveryGateError(t *testing.T) {
	t.Parallel()
	scheme := coverScheme(t)
	h := coverHandle(true)
	h.Plat.PodRecoveryEnabled = true
	boom := fmt.Errorf("recovery list boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).
		WithInterceptorFuncs(interceptor.Funcs{
			List: func(ctx context.Context, cl client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				if _, ok := list.(*corev1.PodList); ok {
					return boom
				}
				return cl.List(ctx, list, opts...)
			},
		}).Build()
	wr := &workload.Reconciler{Client: c, Scheme: scheme}
	opt := sdktypes.PipelineOptions{Client: c, Scheme: scheme, Sink: &coverSink{}, Workloads: &workload.ClusterEnsurer{Reconciler: wr}}
	_, _, done, err := reconcileWorkloadsPhase(context.Background(), opt, h)
	if err == nil || !done {
		t.Fatalf("done=%v err=%v", done, err)
	}
}
