package workload

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"tarantool-operator/pkg/sdk/workload/meta"
)

// Merged from recovery_test.go
func TestReconcilePodRecovery_DisabledByDefault(t *testing.T) {
	t.Parallel()
	s := testScheme(t)
	h := testHandle()
	failed := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo-storage-0-0", Namespace: "ns",
			Labels: testBaseLabels("demo", RoleStorage),
		},
		Status: corev1.PodStatus{Phase: corev1.PodFailed},
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(h.Object, failed).Build()
	res, err := (&Reconciler{Client: c, Scheme: s}).ReconcilePodRecovery(context.Background(), h)
	if err != nil || res.Bounced {
		t.Fatalf("disabled should not bounce: %+v err=%v", res, err)
	}
}

func TestReconcilePodRecovery_BouncesFailed(t *testing.T) {
	t.Parallel()
	s := testScheme(t)
	h := testHandle()
	h.Plat.PodRecoveryEnabled = true
	failed := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo-storage-0-0", Namespace: "ns",
			Labels: testBaseLabels("demo", RoleStorage),
		},
		Status: corev1.PodStatus{Phase: corev1.PodFailed},
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(h.Object, failed).Build()
	res, err := (&Reconciler{Client: c, Scheme: s}).ReconcilePodRecovery(context.Background(), h)
	if err != nil || !res.Bounced {
		t.Fatalf("expected bounce: %+v err=%v", res, err)
	}
}

func TestReconcilePodRecovery_ClearsInvalidBounceAnnotation(t *testing.T) {
	t.Parallel()
	s := testScheme(t)
	h := testHandle()
	h.Plat.PodRecoveryEnabled = true
	h.Object.SetAnnotations(map[string]string{meta.AnnotationPodBounceAt: "not-a-time"})
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(h.Object).Build()
	res, err := (&Reconciler{Client: c, Scheme: s}).ReconcilePodRecovery(context.Background(), h)
	if err != nil {
		t.Fatal(err)
	}
	if res.Bounced {
		t.Fatal("no failed pods")
	}
	var got corev1.ConfigMap
	if err := c.Get(context.Background(), client.ObjectKey{Name: "demo", Namespace: "ns"}, &got); err != nil {
		t.Fatal(err)
	}
	if _, ok := got.Annotations[meta.AnnotationPodBounceAt]; ok {
		t.Fatal("invalid bounce annotation must be cleared")
	}
}

func TestReconcilePVCReplace_DeletesOwningPod(t *testing.T) {
	t.Parallel()
	s := testScheme(t)
	h := testHandle()
	h.Object.SetAnnotations(map[string]string{meta.AnnotationPVCReplace: "data-demo-storage-0-0"})
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo-storage-0-0", Namespace: "ns",
			Labels: testBaseLabels("demo", RoleStorage),
		},
		Spec: corev1.PodSpec{Volumes: []corev1.Volume{{
			Name: "data",
			VolumeSource: corev1.VolumeSource{PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{
				ClaimName: "data-demo-storage-0-0",
			}},
		}}},
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(h.Object, pod).Build()
	res, err := (&Reconciler{Client: c, Scheme: s}).ReconcilePVCReplace(context.Background(), h)
	if err != nil || !res.InProgress {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

func TestReconcilePodRecovery_SkipsUnusableDataPVC(t *testing.T) {
	t.Parallel()
	s := testScheme(t)
	h := testHandle()
	h.Plat.PodRecoveryEnabled = true
	failed := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo-storage-0-0", Namespace: "ns",
			Labels: testBaseLabels("demo", RoleStorage),
		},
		Status: corev1.PodStatus{Phase: corev1.PodFailed},
	}
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name: "data-demo-storage-0-0", Namespace: "ns",
			Annotations:     map[string]string{meta.AnnotationPVCUnusable: "true"},
			Labels:          testBaseLabels("demo", ""),
			OwnerReferences: ownerRefs(h),
		},
		Status: corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimBound},
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(h.Object, failed, pvc).Build()
	res, err := (&Reconciler{Client: c, Scheme: s}).ReconcilePodRecovery(context.Background(), h)
	if err != nil || res.Bounced {
		t.Fatalf("must not bounce with unusable PVC: %+v err=%v", res, err)
	}
}

func TestReconcilePVCReplace_ClearsAnnotationWhenPVCGone(t *testing.T) {
	t.Parallel()
	s := testScheme(t)
	h := testHandle()
	h.Object.SetAnnotations(map[string]string{meta.AnnotationPVCReplace: "data-missing"})
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(h.Object).Build()
	res, err := (&Reconciler{Client: c, Scheme: s}).ReconcilePVCReplace(context.Background(), h)
	if err != nil || !res.Replaced {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	var got corev1.ConfigMap
	if err := c.Get(context.Background(), client.ObjectKey{Name: "demo", Namespace: "ns"}, &got); err != nil {
		t.Fatal(err)
	}
	if _, ok := got.Annotations[meta.AnnotationPVCReplace]; ok {
		t.Fatal("annotation must be cleared")
	}
}

func TestReconcilePVCReplace_DeletesPVCAndClearsUnusable(t *testing.T) {
	t.Parallel()
	s := testScheme(t)
	h := testHandle()
	h.Object.SetAnnotations(map[string]string{meta.AnnotationPVCReplace: "data-demo-storage-0-0"})
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name: "data-demo-storage-0-0", Namespace: "ns",
			Annotations: map[string]string{meta.AnnotationPVCUnusable: "true"},
		},
		Status: corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimBound},
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(h.Object, pvc).Build()
	res, err := (&Reconciler{Client: c, Scheme: s}).ReconcilePVCReplace(context.Background(), h)
	if err != nil || !res.InProgress {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	var gone corev1.PersistentVolumeClaim
	if err := c.Get(context.Background(), client.ObjectKey{Name: pvc.Name, Namespace: "ns"}, &gone); err == nil {
		t.Fatal("pvc should be deleted")
	}
}

func TestReconcilePVCReplace_SkipsPodsWithoutClaim(t *testing.T) {
	t.Parallel()
	s := testScheme(t)
	h := testHandle()
	h.Object.SetAnnotations(map[string]string{meta.AnnotationPVCReplace: "data-demo-storage-0-0"})
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo-storage-0-0", Namespace: "ns",
			Labels: testBaseLabels("demo", RoleStorage),
		},
		Spec: corev1.PodSpec{Volumes: []corev1.Volume{{Name: "tmp", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}}}},
	}
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "data-demo-storage-0-0", Namespace: "ns"},
		Status:     corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimBound},
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(h.Object, pod, pvc).Build()
	res, err := (&Reconciler{Client: c, Scheme: s}).ReconcilePVCReplace(context.Background(), h)
	if err != nil || !res.InProgress {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	var still corev1.Pod
	if err := c.Get(context.Background(), client.ObjectKey{Name: pod.Name, Namespace: "ns"}, &still); err != nil {
		t.Fatal("pod without claim must remain")
	}
}
