package workload

import (
	"context"
	"testing"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/config"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload/meta"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

type testHooks struct {
	bootstrap bool
}

func (h testHooks) RolesCfg() map[string]any              { return config.MetricsExportRolesCfg() }
func (h testHooks) ExtraUsers() []sdktypes.CredentialUser { return nil }
func (h testHooks) ShardingRoles(group string) []string {
	switch group {
	case sdktypes.GroupRouters:
		return []string{"router"}
	case sdktypes.GroupStorages:
		return []string{"storage"}
	default:
		return nil
	}
}
func (h testHooks) BootstrapEnabled() bool              { return h.bootstrap }
func (testHooks) ProductConfigDefaults() map[string]any { return nil }
func (h testHooks) ConfigFingerprintExtra() string      { return "test" }

// testOwner is a Kind-free owner object (ConfigMap) with instance labels.
func testOwner(name, ns string) client.Object {
	return &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:       name,
			Namespace:  ns,
			UID:        types.UID("uid-1"),
			Generation: 3,
			Labels:     map[string]string{meta.InstanceKey: name},
		},
	}
}

func testScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(s)
	_ = appsv1.AddToScheme(s)
	_ = batchv1.AddToScheme(s)
	_ = policyv1.AddToScheme(s)
	return s
}

type handleOpt func(*cluster.Handle)

func withRouter(shards, rf int, enabled bool) handleOpt {
	return func(h *cluster.Handle) {
		h.Plat.Topology.RouterEnabled = enabled
		h.Plat.RouterEnabled = enabled
		h.Plat.Topology.RouterShards = shards
		h.Plat.Topology.RouterReplicas = rf
	}
}

// testHandle builds a Kind-free Handle matching historical baseCluster defaults
// (storage 1×1, router on 1×1, persistence standard/8Gi).
func testHandle(opts ...handleOpt) *cluster.Handle {
	obj := testOwner("demo", "ns")
	h := &cluster.Handle{
		Object: obj,
		Plat: sdktypes.PlatformSpec{
			Topology: sdktypes.TopologySpec{
				StorageShards:   1,
				StorageReplicas: 1,
				RouterEnabled:   true,
				RouterShards:    1,
				RouterReplicas:  1,
			},
			RouterEnabled: true,
			Persistence: sdktypes.PersistenceSpec{
				Size:             "8Gi",
				StorageClassName: "standard",
			},
			TrustBundle: sdktypes.TrustBundleSpec{AutoReload: true},
			Credentials: sdktypes.CredentialsRuntime{
				ClientUser:       "client",
				ClientSecretName: "platform-client",
				ClientSecretKey:  "password",
			},
			ManagedServices: sdktypes.ManagedServicesSpec{
				RouterHeadless:  sdktypes.ManagedServiceSpec{Enabled: true},
				StorageHeadless: sdktypes.ManagedServiceSpec{Enabled: true},
			},
		},
		Config: sdktypes.ConfigDesire{
			BootstrapEnabled:  true,
			BootstrapStrategy: "auto",
			Failover:          sdktypes.FailoverElection,
		},
		Hooks:   testHooks{bootstrap: true},
		Labels:  meta.DefaultLabelScheme(),
		Mutator: sdktypes.NopMutator{},
	}
	for _, o := range opts {
		o(h)
	}
	return h
}

// withClientSecret returns a Secret matching h.Plat.Credentials client password ref.
func withClientSecret(h *cluster.Handle) *corev1.Secret {
	name := h.Plat.Credentials.ClientSecretName
	if name == "" {
		name = "platform-client"
	}
	key := h.Plat.Credentials.ClientSecretKey
	if key == "" {
		key = "password"
	}
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: h.Namespace()},
		Data:       map[string][]byte{key: []byte("test-pass")},
	}
}

func ownerRefs(h *cluster.Handle) []metav1.OwnerReference {
	trueVal := true
	return []metav1.OwnerReference{{
		APIVersion: "v1",
		Kind:       "ConfigMap",
		Name:       h.Name(),
		UID:        h.Object.GetUID(),
		Controller: &trueVal,
	}}
}

func testBaseLabels(instance, role string) map[string]string {
	return meta.BaseLabels(instance, role)
}

func TestEnsureSizedPVC_RejectsLost(t *testing.T) {
	scheme := testScheme(t)
	h := testHandle()
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name: "data-x", Namespace: "ns",
			Labels: map[string]string{
				meta.AppNameKey:  meta.AppNameVal,
				meta.InstanceKey: "demo",
			},
			OwnerReferences: ownerRefs(h),
			Annotations:     map[string]string{meta.AnnotationPVCUnusable: "true"},
		},
		Status: corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimLost},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, pvc).Build()
	r := &Reconciler{Client: c, Scheme: scheme}
	list, err := r.ListUnusablePVCs(context.Background(), h)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("want 1 unusable, got %v", list)
	}
}

func TestPVCUnusableMessage(t *testing.T) {
	if meta.AnnotationPVCUnusable == "" || len(meta.AnnotationPVCUnusable) < 5 {
		t.Fatal("unexpected annotation")
	}
}
