package workload

import (
	"context"
	"fmt"
	"tarantool-operator/pkg/sdk/workload/meta"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestApplyPVCRetentionOnDelete_RetainStripsOwner(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	ctx := context.Background()
	h := testHandle()
	obj := h.Object
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name: "data-demo-storage-0-0", Namespace: "ns",
			Labels:          meta.BaseLabels("demo", meta.RoleStorage),
			OwnerReferences: ownerRefs(h),
		},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(obj, pvc).Build()
	labels := RetentionLabels{
		AppNameKey: meta.AppNameKey, AppNameVal: meta.AppNameVal,
		InstanceKey: meta.InstanceKey, Instance: "demo",
	}
	if err := ApplyPVCRetentionOnDelete(ctx, c, obj, "", labels); err != nil {
		t.Fatal(err)
	}
	var got corev1.PersistentVolumeClaim
	if err := c.Get(ctx, client.ObjectKeyFromObject(pvc), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.OwnerReferences) != 0 {
		t.Fatal("ownerRef should be stripped")
	}
}

func TestApplyPVCRetentionOnDelete_IncompleteLabels(t *testing.T) {
	t.Parallel()
	if err := ApplyPVCRetentionOnDelete(context.Background(), fake.NewClientBuilder().Build(),
		testOwner("demo", "ns"), PVCRetentionRetain, RetentionLabels{}); err == nil {
		t.Fatal("expected label error")
	}
}

func TestApplyPVCRetentionOnDelete_ListError(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	obj := testOwner("demo", "ns")
	boom := fmt.Errorf("list pvc boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(obj).
		WithInterceptorFuncs(interceptor.Funcs{
			List: func(ctx context.Context, cl client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				if _, ok := list.(*corev1.PersistentVolumeClaimList); ok {
					return boom
				}
				return cl.List(ctx, list, opts...)
			},
		}).Build()
	labels := RetentionLabels{
		AppNameKey: meta.AppNameKey, AppNameVal: meta.AppNameVal,
		InstanceKey: meta.InstanceKey, Instance: "demo",
	}
	if err := ApplyPVCRetentionOnDelete(context.Background(), c, obj, PVCRetentionRetain, labels); err == nil {
		t.Fatal("expected list error")
	}
}

func TestApplyPVCRetentionOnDelete_PatchError(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	ctx := context.Background()
	h := testHandle()
	obj := h.Object
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name: "data-demo-storage-0-0", Namespace: "ns",
			Labels:          meta.BaseLabels("demo", meta.RoleStorage),
			OwnerReferences: ownerRefs(h),
		},
	}
	boom := fmt.Errorf("patch pvc boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(obj, pvc).
		WithInterceptorFuncs(interceptor.Funcs{
			Patch: func(ctx context.Context, cl client.WithWatch, o client.Object, patch client.Patch, opts ...client.PatchOption) error {
				if _, ok := o.(*corev1.PersistentVolumeClaim); ok {
					return boom
				}
				return cl.Patch(ctx, o, patch, opts...)
			},
		}).Build()
	labels := RetentionLabels{
		AppNameKey: meta.AppNameKey, AppNameVal: meta.AppNameVal,
		InstanceKey: meta.InstanceKey, Instance: "demo",
	}
	if err := ApplyPVCRetentionOnDelete(ctx, c, obj, PVCRetentionRetain, labels); err == nil {
		t.Fatal("expected patch error")
	}
}

func retentionTestLabels(instance string) RetentionLabels {
	return RetentionLabels{
		AppNameKey: meta.AppNameKey, AppNameVal: meta.AppNameVal,
		InstanceKey: meta.InstanceKey, Instance: instance,
	}
}

// childOwnerRefs mimics the multi-CR layout: the PVC controller is a child
// replicaset object, not the cluster object passed to the retention helper.
func childOwnerRefs() []metav1.OwnerReference {
	yes := true
	return []metav1.OwnerReference{
		{APIVersion: "v1", Kind: "ConfigMap", Name: "rs-a", UID: "uid-rs-a", Controller: &yes},
		{APIVersion: "v1", Kind: "ConfigMap", Name: "extra", UID: "uid-extra"},
	}
}

func retentionPVC(name, instance string, refs []metav1.OwnerReference) *corev1.PersistentVolumeClaim {
	return &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name: name, Namespace: "ns",
			Labels:          meta.BaseLabels(instance, meta.RoleStorage),
			OwnerReferences: refs,
		},
	}
}

func getPVC(t *testing.T, c client.Client, name string) corev1.PersistentVolumeClaim {
	t.Helper()
	var got corev1.PersistentVolumeClaim
	if err := c.Get(context.Background(), client.ObjectKey{Namespace: "ns", Name: name}, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestApplyPVCRetentionOnDelete_StripsChildControlledPVCs(t *testing.T) {
	t.Parallel()
	owner := testOwner("demo", "ns")
	mine := retentionPVC("data-demo-storage-0-0", "demo", childOwnerRefs())
	wal := retentionPVC("wal-demo-storage-0-0", "demo", childOwnerRefs())
	other := retentionPVC("data-other-storage-0-0", "other", childOwnerRefs())
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(owner, mine, wal, other).Build()

	if err := ApplyPVCRetentionOnDelete(context.Background(), c, owner, "", retentionTestLabels("demo")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{mine.Name, wal.Name} {
		if got := getPVC(t, c, name); len(got.OwnerReferences) != 0 {
			t.Fatalf("%s keeps owner references: %+v", name, got.OwnerReferences)
		}
	}
	if got := getPVC(t, c, other.Name); len(got.OwnerReferences) != 2 {
		t.Fatalf("PVC of another instance was touched: %+v", got.OwnerReferences)
	}
}

func TestApplyPVCRetentionOnDelete_DeleteKeepsOwnerRefs(t *testing.T) {
	t.Parallel()
	owner := testOwner("demo", "ns")
	pvc := retentionPVC("data-demo-storage-0-0", "demo", childOwnerRefs())
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(owner, pvc).Build()

	if err := ApplyPVCRetentionOnDelete(context.Background(), c, owner, PVCRetentionDelete, retentionTestLabels("demo")); err != nil {
		t.Fatal(err)
	}
	if got := getPVC(t, c, pvc.Name); len(got.OwnerReferences) != 2 {
		t.Fatalf("policy Delete must keep owner references: %+v", got.OwnerReferences)
	}
}
