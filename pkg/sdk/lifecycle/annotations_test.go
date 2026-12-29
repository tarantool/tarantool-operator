package lifecycle_test

import (
	"context"
	lifecycle "tarantool-operator/pkg/sdk/lifecycle"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/instance"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

// Merged from lifecycle_cover_test.go
func TestUpgradeManager_DeletesReplicaFirst(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	obj := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "ns", UID: "u"}}
	trueVal := true
	owner := []metav1.OwnerReference{{APIVersion: "v1", Kind: "ConfigMap", Name: "demo", UID: "u", Controller: &trueVal}}
	mk := func(name, role, shard, rep, img string) *corev1.Pod {
		return &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name: name, Namespace: "ns", OwnerReferences: owner,
				Labels: map[string]string{
					"app.kubernetes.io/name": "tarantool", "app.kubernetes.io/instance": "demo",
					instance.LabelRole: role, instance.LabelShard: shard, instance.LabelReplica: rep,
				},
			},
			Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: img}}},
		}
	}
	primary := mk("p-primary", sdktypes.RoleStorage, "0", "0", "old:1")
	replica := mk("p-replica", sdktypes.RoleStorage, "0", "1", "old:1")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(obj, primary, replica).Build()
	h := &cluster.Handle{
		Object: obj,
		Labels: sdktypes.LabelScheme{
			AppNameKey: "app.kubernetes.io/name", AppNameVal: "tarantool",
			InstanceKey: "app.kubernetes.io/instance",
		},
		Plat: sdktypes.PlatformSpec{Images: sdktypes.ImagesSpec{App: "new:2"}},
	}
	res, err := (&lifecycle.UpgradeManager{Client: c}).Reconcile(context.Background(), h)
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted != "p-replica" {
		t.Fatalf("want replica first, got %+v", res)
	}
	var list corev1.PodList
	_ = c.List(context.Background(), &list, client.InNamespace("ns"))
	if len(list.Items) != 1 || list.Items[0].Name != "p-primary" {
		t.Fatalf("%v", list.Items)
	}
}

func TestUpgradeManager_SwitchoverWaits(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	obj := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "ns", UID: "u"}}
	trueVal := true
	owner := []metav1.OwnerReference{{APIVersion: "v1", Kind: "ConfigMap", Name: "demo", UID: "u", Controller: &trueVal}}
	mk := func(name, shard, rep, img string, ready bool) *corev1.Pod {
		p := &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name: name, Namespace: "ns", OwnerReferences: owner,
				Labels: map[string]string{
					"app.kubernetes.io/name": "tarantool", "app.kubernetes.io/instance": "demo",
					instance.LabelRole: sdktypes.RoleStorage, instance.LabelShard: shard, instance.LabelReplica: rep,
				},
			},
			Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: img}}},
		}
		if ready {
			p.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}
		}
		return p
	}
	primary := mk("p-primary", "0", "0", "old:1", true)
	replica := mk("p-replica", "0", "1", "new:2", false)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(obj, primary, replica).Build()
	h := &cluster.Handle{
		Object: obj,
		Labels: sdktypes.LabelScheme{
			AppNameKey: "app.kubernetes.io/name", AppNameVal: "tarantool",
			InstanceKey: "app.kubernetes.io/instance",
		},
		Plat: sdktypes.PlatformSpec{
			Images:              sdktypes.ImagesSpec{App: "new:2"},
			Topology:            sdktypes.TopologySpec{StorageReplicas: 2},
			PrimaryUpdateMethod: lifecycle.PrimaryUpdateMethodSwitchover,
		},
	}
	res, err := (&lifecycle.UpgradeManager{Client: c}).Reconcile(context.Background(), h)
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted != "" || !res.InProgress {
		t.Fatalf("want wait, got %+v", res)
	}
}

func TestRebalanceManager_InitialTopology(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = batchScheme(scheme)
	obj := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "ns"}}
	h := &cluster.Handle{
		Object: obj,
		Hooks:  bootHooks{},
		Plat:   sdktypes.PlatformSpec{Topology: sdktypes.TopologySpec{StorageShards: 1, StorageReplicas: 1}},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(obj).Build()
	res, err := (&lifecycle.RebalanceManager{Client: c, Scheme: scheme}).Reconcile(context.Background(), h, "jobs:1", true)
	if err != nil {
		t.Fatal(err)
	}
	if !res.ApplyFP || res.Phase != lifecycle.RebalancePhaseIdle {
		t.Fatalf("%+v", res)
	}
}

type bootHooks struct{ nopHooks }

func (bootHooks) BootstrapEnabled() bool { return true }

func batchScheme(scheme *runtime.Scheme) error {
	return clientgoscheme.AddToScheme(scheme)
}

type nopHooks struct{}

func (nopHooks) RolesCfg() map[string]any              { return nil }
func (nopHooks) ExtraUsers() []sdktypes.CredentialUser { return nil }
func (nopHooks) ShardingRoles(string) []string         { return nil }
func (nopHooks) BootstrapEnabled() bool                { return false }
func (nopHooks) ProductConfigDefaults() map[string]any { return nil }
func (nopHooks) ConfigFingerprintExtra() string        { return "" }

func TestRebalanceManager_SkipsWhenBootstrapDisabled(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	obj := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "x", Namespace: "ns"}}
	h := &cluster.Handle{Object: obj, Hooks: nopHooks{}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(obj).Build()
	res, err := (&lifecycle.RebalanceManager{Client: c, Scheme: scheme}).Reconcile(context.Background(), h, "jobs:1", true)
	if err != nil {
		t.Fatal(err)
	}
	if res.Phase != lifecycle.RebalancePhaseIdle {
		t.Fatalf("phase=%q", res.Phase)
	}
}

func TestUpgradeManager_NoDesiredImage(t *testing.T) {
	obj := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "x", Namespace: "ns"}}
	h := &cluster.Handle{
		Object: obj,
		Labels: sdktypes.LabelScheme{},
	}
	c := fake.NewClientBuilder().Build()
	res, err := (&lifecycle.UpgradeManager{Client: c}).Reconcile(context.Background(), h)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Done {
		t.Fatal("expected done")
	}
}
