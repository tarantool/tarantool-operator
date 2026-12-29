package lifecycle_test

import (
	"context"
	"strings"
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

// Merged from upgrade_cover_test.go
func TestUpgradeManager_SwitchoverDeletesPrimary(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	obj := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "ns", UID: "u"}}
	trueVal := true
	owner := []metav1.OwnerReference{{APIVersion: "v1", Kind: "ConfigMap", Name: "demo", UID: "u", Controller: &trueVal}}
	mk := func(name, rep, img string, ready bool) *corev1.Pod {
		p := &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name: name, Namespace: "ns", OwnerReferences: owner,
				Labels: map[string]string{
					"app.kubernetes.io/name": "tarantool", "app.kubernetes.io/instance": "demo",
					instance.LabelRole: sdktypes.RoleStorage, instance.LabelShard: "0", instance.LabelReplica: rep,
				},
			},
			Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: img}}},
		}
		if ready {
			p.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}
		}
		return p
	}
	primary := mk("p-primary", "0", "old:1", true)
	replica := mk("p-replica", "1", "new:2", true)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(obj, primary, replica).Build()
	h := &cluster.Handle{
		Object: obj,
		Labels: sdktypes.LabelScheme{
			AppNameKey: "app.kubernetes.io/name", AppNameVal: "tarantool",
			InstanceKey: "app.kubernetes.io/instance",
		},
		Plat: sdktypes.PlatformSpec{
			Images:              sdktypes.ImagesSpec{App: "new:2"},
			PrimaryUpdateMethod: lifecycle.PrimaryUpdateMethodSwitchover,
		},
	}
	res, err := (&lifecycle.UpgradeManager{Client: c}).Reconcile(context.Background(), h)
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted != "p-primary" {
		t.Fatalf("switchover should delete primary: %+v", res)
	}
}

func TestUpgradeManager_SortReplicasBeforePrimary(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	obj := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "ns", UID: "u"}}
	trueVal := true
	owner := []metav1.OwnerReference{{APIVersion: "v1", Kind: "ConfigMap", Name: "demo", UID: "u", Controller: &trueVal}}
	mk := func(name, rep, img string) *corev1.Pod {
		return &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name: name, Namespace: "ns", OwnerReferences: owner,
				Labels: map[string]string{
					"app.kubernetes.io/name": "tarantool", "app.kubernetes.io/instance": "demo",
					instance.LabelRole: sdktypes.RoleStorage, instance.LabelShard: "0", instance.LabelReplica: rep,
				},
			},
			Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: img}}},
		}
	}
	primary := mk("p-primary", "0", "old:1")
	replicaHigh := mk("p-replica-2", "2", "old:1")
	replicaLow := mk("p-replica-1", "1", "old:1")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(obj, primary, replicaHigh, replicaLow).Build()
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
	if res.Deleted != "p-replica-2" {
		t.Fatalf("higher replica first: %+v", res)
	}
}

func TestUpgradeManager_QuorumBlocksDelete(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	obj := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "ns", UID: "u"}}
	trueVal := true
	owner := []metav1.OwnerReference{{APIVersion: "v1", Kind: "ConfigMap", Name: "demo", UID: "u", Controller: &trueVal}}
	mk := func(name, rep, img string, ready bool) *corev1.Pod {
		p := &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name: name, Namespace: "ns", OwnerReferences: owner,
				Labels: map[string]string{
					"app.kubernetes.io/name": "tarantool", "app.kubernetes.io/instance": "demo",
					instance.LabelRole: sdktypes.RoleStorage, instance.LabelShard: "0", instance.LabelReplica: rep,
				},
			},
			Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: img}}},
		}
		if ready {
			p.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}
		}
		return p
	}
	pods := []*corev1.Pod{
		mk("p-0", "0", "old:1", true),
		mk("p-1", "1", "old:1", true),
		mk("p-2", "2", "new:2", false),
	}
	objs := []client.Object{obj}
	for _, p := range pods {
		objs = append(objs, p)
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objs...).Build()
	h := &cluster.Handle{
		Object: obj,
		Labels: sdktypes.LabelScheme{
			AppNameKey: "app.kubernetes.io/name", AppNameVal: "tarantool",
			InstanceKey: "app.kubernetes.io/instance",
		},
		Plat: sdktypes.PlatformSpec{
			Images:   sdktypes.ImagesSpec{App: "new:2"},
			Topology: sdktypes.TopologySpec{StorageReplicas: 3},
		},
	}
	res, err := (&lifecycle.UpgradeManager{Client: c}).Reconcile(context.Background(), h)
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted != "" || !res.InProgress || !strings.Contains(res.Message, "quorum") {
		t.Fatalf("expected quorum wait: %+v", res)
	}
}

func TestUpgradeManager_RestartWaitsForReadyPeerBeforePrimary(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	obj := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "ns", UID: "u"}}
	trueVal := true
	owner := []metav1.OwnerReference{{APIVersion: "v1", Kind: "ConfigMap", Name: "demo", UID: "u", Controller: &trueVal}}
	mk := func(name, rep, img string, ready bool) *corev1.Pod {
		p := &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name: name, Namespace: "ns", OwnerReferences: owner,
				Labels: map[string]string{
					"app.kubernetes.io/name": "tarantool", "app.kubernetes.io/instance": "demo",
					instance.LabelRole: sdktypes.RoleStorage, instance.LabelShard: "0", instance.LabelReplica: rep,
					instance.LabelVShardRole: "primary",
				},
			},
			Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: img}}},
		}
		if rep != "0" {
			p.Labels[instance.LabelVShardRole] = "replica"
		}
		if ready {
			p.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}
		}
		return p
	}
	primary := mk("p-primary", "0", "old:1", true)
	replica := mk("p-replica", "1", "new:2", false)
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
			PrimaryUpdateMethod: lifecycle.PrimaryUpdateMethodRestart,
		},
	}
	res, err := (&lifecycle.UpgradeManager{Client: c}).Reconcile(context.Background(), h)
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted != "" || !res.InProgress || !strings.Contains(res.Message, "ready peer") {
		t.Fatalf("restart should wait for ready peer before primary: %+v", res)
	}
}
