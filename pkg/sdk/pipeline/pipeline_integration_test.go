package pipeline

import (
	"context"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/config"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload"
	"tarantool-operator/pkg/sdk/workload/meta"
)

type integrationHooks struct{}

func (integrationHooks) RolesCfg() map[string]any              { return config.MetricsExportRolesCfg() }
func (integrationHooks) ExtraUsers() []sdktypes.CredentialUser { return nil }
func (integrationHooks) ShardingRoles(string) []string         { return []string{"storage"} }
func (integrationHooks) BootstrapEnabled() bool                { return false }
func (integrationHooks) ProductConfigDefaults() map[string]any { return nil }
func (integrationHooks) ConfigFingerprintExtra() string        { return "integration" }

func integrationHandle() *cluster.Handle {
	obj := coverOwner("demo", "ns")
	return &cluster.Handle{
		Object: obj,
		Hooks:  integrationHooks{},
		Labels: meta.DefaultLabelScheme(),
		Plat: sdktypes.PlatformSpec{
			Topology: sdktypes.TopologySpec{
				StorageShards: 1, StorageReplicas: 1,
				RouterEnabled: false,
			},
			RouterEnabled: false,
			Images:        sdktypes.ImagesSpec{App: "app:1", Jobs: "jobs:1"},
			Persistence:   sdktypes.PersistenceSpec{Size: "8Gi", StorageClassName: "standard"},
			Credentials: sdktypes.CredentialsRuntime{
				ClientUser: "client", ClientSecretName: "platform-client", ClientSecretKey: "password",
			},
		},
		Config: sdktypes.ConfigDesire{
			BootstrapEnabled:  false,
			BootstrapStrategy: "auto",
			Failover:          sdktypes.FailoverElection,
			Publish:           sdktypes.PublishTarget{Mode: "file"},
		},
		Mutator: sdktypes.NopMutator{},
	}
}

func clientCredSecret(h *cluster.Handle) *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: h.Plat.Credentials.ClientSecretName, Namespace: h.Namespace()},
		Data:       map[string][]byte{h.Plat.Credentials.ClientSecretKey: []byte("test-pass")},
	}
}

// TestReconcile_Integration_MinimalCluster runs the full pipeline on a minimal
// storage Handle and asserts core objects were materialized (workloads + config publish).
func TestReconcile_Integration_MinimalCluster(t *testing.T) {
	t.Parallel()
	scheme := coverScheme(t)
	h := integrationHandle()
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, clientCredSecret(h)).Build()
	wr := &workload.Reconciler{Client: c, Scheme: scheme, MaxPodDeletesPerReconcile: 2}
	s := &coverSink{}
	r := &Reconciler{Options: sdktypes.PipelineOptions{
		Client: c, Scheme: scheme, Hooks: integrationHooks{}, Sink: s,
		Workloads: &workload.ClusterEnsurer{Reconciler: wr}, JobsImage: "jobs:1", Labels: h.Labels,
		DisableUpgrade: true, DisableRebalance: true,
	}}
	res, err := r.Reconcile(context.Background(), h)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	// Post-config discover/backup may requeue; workloads and config must still be applied.
	if res.Requeue && s.failed != "" {
		t.Fatalf("unexpected failure: %q", s.failed)
	}

	assertObjectExists(t, c, &corev1.Secret{}, workload.CredentialsSecretName(h), "ns")
	assertObjectExists(t, c, &corev1.ConfigMap{}, config.ConfigMapName(h), "ns")

	owner := h.Object
	anns := owner.GetAnnotations()
	if anns == nil || anns[config.AnnotationConfigPublished] == "" {
		t.Fatal("expected config publish fingerprint annotation")
	}
}

func assertObjectExists(t *testing.T, c client.Client, obj client.Object, name, ns string) {
	t.Helper()
	if err := c.Get(context.Background(), types.NamespacedName{Name: name, Namespace: ns}, obj); err != nil {
		t.Fatalf("missing %T %s/%s: %v", obj, ns, name, err)
	}
}

// TestReconcile_ClusterEnsurer_RunsConfigPhase guards the multi-CR wiring.
// operators/tt passes a *workload.ClusterEnsurer as Workloads. The config phase
// must still run, and the wrapper must keep reconciling cluster-wide objects only.
func TestReconcile_ClusterEnsurer_RunsConfigPhase(t *testing.T) {
	t.Parallel()
	scheme := coverScheme(t)
	h := integrationHandle()
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, clientCredSecret(h)).Build()
	wr := &workload.Reconciler{Client: c, Scheme: scheme, MaxPodDeletesPerReconcile: 2}
	r := &Reconciler{Options: sdktypes.PipelineOptions{
		Client: c, Scheme: scheme, Hooks: integrationHooks{}, Sink: &coverSink{},
		Workloads: &workload.ClusterEnsurer{Reconciler: wr}, JobsImage: "jobs:1", Labels: h.Labels,
		DisableUpgrade: true, DisableRebalance: true,
	}}
	if _, err := r.Reconcile(context.Background(), h); err != nil {
		t.Fatalf("reconcile: %v", err)
	}

	assertObjectExists(t, c, &corev1.ConfigMap{}, config.ConfigMapName(h), "ns")
	anns := h.Object.GetAnnotations()
	if anns == nil || anns[config.AnnotationConfigPublished] == "" {
		t.Fatal("config phase did not run: missing config publish fingerprint annotation")
	}

	var pod corev1.Pod
	key := types.NamespacedName{Name: "demo-storage-0-0", Namespace: "ns"}
	if err := c.Get(context.Background(), key, &pod); !apierrors.IsNotFound(err) {
		t.Fatalf("ClusterEnsurer must not create storage pods, got err=%v", err)
	}
}

// TestReconcile_ClusterEnsurer_RunsRecoveryGates proves the recovery gates run
// on the multi-CR path, where Workloads is a *workload.ClusterEnsurer.
func TestReconcile_ClusterEnsurer_RunsRecoveryGates(t *testing.T) {
	t.Parallel()
	scheme := coverScheme(t)
	h := integrationHandle()
	h.Plat.PodRecoveryEnabled = true
	failed := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo-storage-0-0", Namespace: "ns",
			Labels: meta.BaseLabels("demo", meta.RoleStorage),
		},
		Status: corev1.PodStatus{Phase: corev1.PodFailed},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, clientCredSecret(h), failed).Build()
	wr := &workload.Reconciler{Client: c, Scheme: scheme, MaxPodDeletesPerReconcile: 2}
	sink := &coverSink{}
	r := &Reconciler{Options: sdktypes.PipelineOptions{
		Client: c, Scheme: scheme, Hooks: integrationHooks{}, Sink: sink,
		Workloads: &workload.ClusterEnsurer{Reconciler: wr}, JobsImage: "jobs:1", Labels: h.Labels,
		DisableUpgrade: true, DisableRebalance: true,
	}}
	if _, err := r.Reconcile(context.Background(), h); err != nil {
		t.Fatalf("reconcile: %v", err)
	}

	var pod corev1.Pod
	key := types.NamespacedName{Name: "demo-storage-0-0", Namespace: "ns"}
	if err := c.Get(context.Background(), key, &pod); !apierrors.IsNotFound(err) {
		t.Fatalf("failed pod must be bounced by the recovery gate, got err=%v", err)
	}
	if !strings.HasPrefix(sink.progressing, "Recovery|") {
		t.Fatalf("progressing = %q, want reason Recovery", sink.progressing)
	}
}

func readyStoragePod() *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "storages-001-0", Namespace: "ns",
			Labels: meta.BaseLabels("demo", meta.RoleStorage),
		},
		Status: corev1.PodStatus{
			Phase:      corev1.PodRunning,
			Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}},
		},
	}
}

// The status sink only learned about progress, never about completion, so a
// cluster stayed "Progressing" after its bootstrap finished. The last step of
// a pass that ran every phase must report Ready, and only when the pods are.
func TestReportReady(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		pods      []client.Object
		wantReady bool
	}{
		"all pods ready": {pods: []client.Object{readyStoragePod()}, wantReady: true},
		"pod missing":    {wantReady: false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			scheme := coverScheme(t)
			h := integrationHandle()
			objs := append([]client.Object{h.Object}, tc.pods...)
			c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objs...).Build()
			s := &coverSink{}
			opt := sdktypes.PipelineOptions{Client: c, Scheme: scheme, Sink: s, Labels: h.Labels}
			if err := reportReady(context.Background(), opt, h); err != nil {
				t.Fatal(err)
			}
			if got := s.ready != ""; got != tc.wantReady {
				t.Fatalf("SetReady called = %v, want %v", got, tc.wantReady)
			}
		})
	}
}
