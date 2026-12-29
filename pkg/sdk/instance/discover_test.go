package instance_test

import (
	"context"
	instance "tarantool-operator/pkg/sdk/instance"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"tarantool-operator/pkg/sdk/cluster"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

// Merged from discover_handle_test.go
func testLabels() sdktypes.LabelScheme {
	return sdktypes.LabelScheme{
		AppNameKey:  "app.kubernetes.io/name",
		AppNameVal:  "tarantool",
		InstanceKey: "app.kubernetes.io/instance",
	}
}

func TestDiscover_ReplicaZeroIsPrimary(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = corev1.AddToScheme(scheme)
	owner := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{
		Name: "demo", Namespace: "ns", UID: "u1",
		Labels: map[string]string{"app.kubernetes.io/instance": "demo"},
	}}
	trueVal := true
	ownerRefs := []metav1.OwnerReference{{
		APIVersion: "v1", Kind: "ConfigMap", Name: "demo", UID: "u1", Controller: &trueVal,
	}}
	p0 := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{
		Name: "demo-storage-0-0", Namespace: "ns", OwnerReferences: ownerRefs,
		Labels: map[string]string{
			"app.kubernetes.io/name":     "tarantool",
			"app.kubernetes.io/instance": "demo",
			instance.LabelRole:           instance.RoleStorage,
			instance.LabelShard:          "0",
			instance.LabelReplica:        "0",
		},
	}}
	p1 := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{
		Name: "demo-storage-0-1", Namespace: "ns", OwnerReferences: ownerRefs,
		Labels: map[string]string{
			"app.kubernetes.io/name":     "tarantool",
			"app.kubernetes.io/instance": "demo",
			instance.LabelRole:           instance.RoleStorage,
			instance.LabelShard:          "0",
			instance.LabelReplica:        "1",
		},
	}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(owner, p0, p1).Build()
	h := &cluster.Handle{Object: owner, Labels: testLabels()}
	snap, err := instance.Discover(context.Background(), c, h)
	if err != nil {
		t.Fatal(err)
	}
	if !snap.IsPrimary("demo-storage-0-0") || snap.IsPrimary("demo-storage-0-1") {
		t.Fatalf("primaries=%v", snap.Primaries)
	}
}
