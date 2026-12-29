package ops_test

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/ops"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

// Merged from ops_test.go
func TestReconcileRestoreEarly_NoRestore(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	obj := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "ns"}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(obj).Build()
	h := &cluster.Handle{Object: obj}
	res, ctrlRes, err := ops.ReconcileRestoreEarly(context.Background(), c, scheme, h, "jobs:1")
	if err != nil || res.Blocked || !ctrlRes.IsZero() {
		t.Fatalf("%+v %+v %v", res, ctrlRes, err)
	}
}

func TestReconcileRestoreEarly_ScaffoldPending(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	obj := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "ns"}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(obj).Build()
	h := &cluster.Handle{
		Object: obj,
		Ops:    sdktypes.OpsDesire{Restore: sdktypes.RestoreSpec{Enabled: true, Destination: "s3://b", S3SecretRef: "s3"}},
		Labels: sdktypes.LabelScheme{AppNameKey: "app.kubernetes.io/name", AppNameVal: "tarantool", InstanceKey: "app.kubernetes.io/instance"},
		Plat:   sdktypes.PlatformSpec{Topology: sdktypes.TopologySpec{StorageShards: 1, StorageReplicas: 1}},
	}
	res, _, err := ops.ReconcileRestoreEarly(context.Background(), c, scheme, h, "jobs:1")
	if err != nil {
		t.Fatal(err)
	}
	if res.Blocked {
		t.Fatal("scaffold wait must not block")
	}
	if res.RestorePhase == "" && res.RestoreMessage == "" {
		t.Fatalf("%+v", res)
	}
}

func TestReconcileBackup_Off(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	obj := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "ns"}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(obj).Build()
	h := &cluster.Handle{Object: obj}
	if _, err := ops.ReconcileBackup(context.Background(), c, scheme, h, "jobs:1"); err != nil {
		t.Fatal(err)
	}
}

func TestReconcileBackup_Errors(t *testing.T) {
	t.Parallel()
	if _, err := ops.ReconcileBackup(context.Background(), nil, nil, nil, ""); err == nil {
		t.Fatal("nil client")
	}
}
