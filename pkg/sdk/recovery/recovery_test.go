package recovery_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	recovery "tarantool-operator/pkg/sdk/recovery"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"tarantool-operator/pkg/sdk/cluster"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload/meta"
)

func testHandle(enabled bool, anns map[string]string) *cluster.Handle {
	obj := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo", Namespace: "ns", UID: "uid-1",
			Labels:      map[string]string{meta.InstanceKey: "demo"},
			Annotations: anns,
		},
	}
	return &cluster.Handle{
		Object: obj,
		Plat:   sdktypes.PlatformSpec{PodRecoveryEnabled: enabled},
		Labels: meta.DefaultLabelScheme(),
	}
}

func testScheme() *runtime.Scheme {
	s := runtime.NewScheme()
	_ = corev1.AddToScheme(s)
	return s
}

func storagePod(phase corev1.PodPhase) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo-storage-0-0", Namespace: "ns",
			Labels: meta.BaseLabels("demo", meta.RoleStorage),
		},
		Status: corev1.PodStatus{Phase: phase},
	}
}

func ownerRefs(h *cluster.Handle) []metav1.OwnerReference {
	t := true
	return []metav1.OwnerReference{{
		APIVersion: "v1", Kind: "ConfigMap", Name: h.Name(), UID: h.Object.GetUID(), Controller: &t,
	}}
}

func TestPodNeedsBounce(t *testing.T) {
	t.Parallel()
	if recovery.PodNeedsBounce(&corev1.Pod{Status: corev1.PodStatus{Phase: corev1.PodRunning}}) {
		t.Fatal("running pod")
	}
	if !recovery.PodNeedsBounce(storagePod(corev1.PodFailed)) {
		t.Fatal("failed pod")
	}
	if !recovery.PodNeedsBounce(storagePod(corev1.PodUnknown)) {
		t.Fatal("unknown pod")
	}
	crash := storagePod(corev1.PodRunning)
	crash.Status.ContainerStatuses = []corev1.ContainerStatus{{
		RestartCount: 3,
		State:        corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}},
	}}
	if !recovery.PodNeedsBounce(crash) {
		t.Fatal("crash loop")
	}
	nodeLost := storagePod(corev1.PodPending)
	nodeLost.Status.Conditions = []corev1.PodCondition{{
		Type: corev1.PodScheduled, Status: corev1.ConditionFalse, Reason: "NodeLost",
	}}
	if !recovery.PodNeedsBounce(nodeLost) {
		t.Fatal("node lost")
	}
	deleting := storagePod(corev1.PodFailed)
	now := metav1.Now()
	deleting.DeletionTimestamp = &now
	if recovery.PodNeedsBounce(deleting) {
		t.Fatal("deleting pod")
	}
}

func TestReconcilePodRecovery(t *testing.T) {
	t.Parallel()
	scheme := testScheme()
	ctx := context.Background()

	h := testHandle(false, nil)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, storagePod(corev1.PodFailed)).Build()
	res, err := (&recovery.Reconciler{Client: c}).ReconcilePodRecovery(ctx, h)
	if err != nil || res.Bounced {
		t.Fatalf("disabled: %+v err=%v", res, err)
	}

	h = testHandle(true, nil)
	c = fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, storagePod(corev1.PodFailed)).Build()
	res, err = (&recovery.Reconciler{Client: c}).ReconcilePodRecovery(ctx, h)
	if err != nil || !res.Bounced {
		t.Fatalf("bounce: %+v err=%v", res, err)
	}

	h = testHandle(true, map[string]string{meta.AnnotationPodBounceAt: time.Now().UTC().Format(time.RFC3339)})
	c = fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, storagePod(corev1.PodFailed)).Build()
	res, err = (&recovery.Reconciler{Client: c}).ReconcilePodRecovery(ctx, h)
	if err != nil || res.Bounced || res.Message != "pod bounce cooldown" {
		t.Fatalf("cooldown: %+v err=%v", res, err)
	}

	h = testHandle(true, map[string]string{meta.AnnotationPodBounceAt: "bad-time"})
	c = fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	_, err = (&recovery.Reconciler{Client: c}).ReconcilePodRecovery(ctx, h)
	if err != nil {
		t.Fatal(err)
	}
	var got corev1.ConfigMap
	if err := c.Get(ctx, client.ObjectKey{Name: "demo", Namespace: "ns"}, &got); err != nil {
		t.Fatal(err)
	}
	if _, ok := got.Annotations[meta.AnnotationPodBounceAt]; ok {
		t.Fatal("invalid bounce cleared")
	}
}

func TestReconcilePVCReplace(t *testing.T) {
	t.Parallel()
	scheme := testScheme()
	ctx := context.Background()

	h := testHandle(false, nil)
	res, err := (&recovery.Reconciler{Client: fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()}).
		ReconcilePVCReplace(ctx, h)
	if err != nil || res.Message != "no pvc-replace annotation" {
		t.Fatalf("no annotation: %+v err=%v", res, err)
	}

	h = testHandle(false, map[string]string{meta.AnnotationPVCReplace: "data-missing"})
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	res, err = (&recovery.Reconciler{Client: c}).ReconcilePVCReplace(ctx, h)
	if err != nil || !res.Replaced {
		t.Fatalf("pvc gone: %+v err=%v", res, err)
	}

	h = testHandle(false, map[string]string{meta.AnnotationPVCReplace: "data-demo-storage-0-0"})
	pod := storagePod(corev1.PodRunning)
	pod.Spec.Volumes = []corev1.Volume{{
		Name: "data",
		VolumeSource: corev1.VolumeSource{
			PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "data-demo-storage-0-0"},
		},
	}}
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name: "data-demo-storage-0-0", Namespace: "ns",
			Annotations: map[string]string{meta.AnnotationPVCUnusable: "true"},
		},
		Status: corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimBound},
	}
	c = fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, pod, pvc).Build()
	res, err = (&recovery.Reconciler{Client: c}).ReconcilePVCReplace(ctx, h)
	if err != nil || !res.InProgress {
		t.Fatalf("delete pod first: %+v err=%v", res, err)
	}
}

func TestListUnusablePVCs(t *testing.T) {
	t.Parallel()
	scheme := testScheme()
	h := testHandle(false, nil)
	lost := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name: "data-demo-storage-0-0", Namespace: "ns",
			Labels:          meta.BaseLabels("demo", meta.RoleStorage),
			OwnerReferences: ownerRefs(h),
		},
		Status: corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimLost},
	}
	ok := lost.DeepCopy()
	ok.Name = "data-demo-storage-0-1"
	ok.Status.Phase = corev1.ClaimBound
	foreign := lost.DeepCopy()
	foreign.Name = "foreign"
	foreign.OwnerReferences = nil
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, lost, ok, foreign).Build()
	names, err := (&recovery.Reconciler{Client: c}).ListUnusablePVCs(context.Background(), h)
	if err != nil || len(names) != 1 || names[0] != lost.Name {
		t.Fatalf("unusable=%v err=%v", names, err)
	}
}

func TestReconcilePodRecovery_BouncesRouter(t *testing.T) {
	t.Parallel()
	scheme := testScheme()
	ctx := context.Background()
	h := testHandle(true, nil)
	failed := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo-router-0-0", Namespace: "ns",
			Labels: meta.BaseLabels("demo", meta.RoleRouter),
		},
		Status: corev1.PodStatus{Phase: corev1.PodFailed},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, failed).Build()
	res, err := (&recovery.Reconciler{Client: c}).ReconcilePodRecovery(ctx, h)
	if err != nil || !res.Bounced {
		t.Fatalf("router bounce: %+v err=%v", res, err)
	}
}

func TestReconcilePodRecovery_BouncesAndPatchesAnnotation(t *testing.T) {
	t.Parallel()
	scheme := testScheme()
	ctx := context.Background()
	h := testHandle(true, nil)
	h.Labels = meta.DefaultLabelScheme()
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, storagePod(corev1.PodFailed)).Build()
	res, err := (&recovery.Reconciler{Client: c}).ReconcilePodRecovery(ctx, h)
	if err != nil || !res.Bounced {
		t.Fatalf("bounce: %+v err=%v", res, err)
	}
	var got corev1.ConfigMap
	if err := c.Get(ctx, client.ObjectKey{Name: "demo", Namespace: "ns"}, &got); err != nil {
		t.Fatal(err)
	}
	if got.Annotations[meta.AnnotationPodBounceAt] == "" {
		t.Fatal("bounce annotation missing")
	}
}

func TestReconcilePodRecovery_SkipsOtherRoles(t *testing.T) {
	t.Parallel()
	scheme := testScheme()
	h := testHandle(true, nil)
	other := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo-other-0", Namespace: "ns",
			Labels: meta.BaseLabels("demo", "other"),
		},
		Status: corev1.PodStatus{Phase: corev1.PodFailed},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, other).Build()
	res, err := (&recovery.Reconciler{Client: c}).ReconcilePodRecovery(context.Background(), h)
	if err != nil || res.Bounced || res.Message != "no failed pods to bounce" {
		t.Fatalf("%+v err=%v", res, err)
	}
}

func TestReconcilePodRecovery_UsesDefaultLabelScheme(t *testing.T) {
	t.Parallel()
	scheme := testScheme()
	h := testHandle(true, nil)
	h.Labels = sdktypes.LabelScheme{}
	failed := storagePod(corev1.PodFailed)
	failed.Labels = meta.BaseLabels("demo", meta.RoleStorage)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, failed).Build()
	res, err := (&recovery.Reconciler{Client: c}).ReconcilePodRecovery(context.Background(), h)
	if err != nil || !res.Bounced {
		t.Fatalf("default labels: %+v err=%v", res, err)
	}
}

func TestReconcilePVCReplace_FullDeleteFlow(t *testing.T) {
	t.Parallel()
	scheme := testScheme()
	ctx := context.Background()
	h := testHandle(false, map[string]string{meta.AnnotationPVCReplace: "data-demo-storage-0-0"})
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name: "data-demo-storage-0-0", Namespace: "ns",
			Annotations: map[string]string{meta.AnnotationPVCUnusable: "true"},
		},
		Status: corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimBound},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, pvc).Build()
	res, err := (&recovery.Reconciler{Client: c}).ReconcilePVCReplace(ctx, h)
	if err != nil || !res.InProgress {
		t.Fatalf("delete pvc: %+v err=%v", res, err)
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(pvc), &corev1.PersistentVolumeClaim{}); err == nil {
		t.Fatal("pvc should be gone")
	}
}

func TestReconcilePVCReplace_ListPodsError(t *testing.T) {
	t.Parallel()
	scheme := testScheme()
	h := testHandle(false, map[string]string{meta.AnnotationPVCReplace: "data-x"})
	boom := fmt.Errorf("list boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).
		WithInterceptorFuncs(interceptor.Funcs{
			List: func(ctx context.Context, cl client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				if _, ok := list.(*corev1.PodList); ok {
					return boom
				}
				return cl.List(ctx, list, opts...)
			},
		}).Build()
	_, err := (&recovery.Reconciler{Client: c}).ReconcilePVCReplace(context.Background(), h)
	if !errors.Is(err, boom) {
		t.Fatalf("err=%v", err)
	}
}

func TestPodNeedsBounce_CrashLoopBelowThreshold(t *testing.T) {
	t.Parallel()
	p := storagePod(corev1.PodRunning)
	p.Status.ContainerStatuses = []corev1.ContainerStatus{{
		RestartCount: 1,
		State:        corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}},
	}}
	if recovery.PodNeedsBounce(p) {
		t.Fatal("restart count below threshold")
	}
}

func TestReconcilePodRecovery_ClearInvalidBounceError(t *testing.T) {
	t.Parallel()
	scheme := testScheme()
	h := testHandle(true, map[string]string{meta.AnnotationPodBounceAt: "bad-time"})
	boom := fmt.Errorf("patch boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).
		WithInterceptorFuncs(interceptor.Funcs{
			Patch: func(ctx context.Context, cl client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
				if _, ok := obj.(*corev1.ConfigMap); ok {
					return boom
				}
				return cl.Patch(ctx, obj, patch, opts...)
			},
		}).Build()
	_, err := (&recovery.Reconciler{Client: c}).ReconcilePodRecovery(context.Background(), h)
	if err == nil {
		t.Fatal("expected clear bounce error")
	}
}

func TestReconcilePodRecovery_ListUnusableError(t *testing.T) {
	t.Parallel()
	scheme := testScheme()
	h := testHandle(true, nil)
	boom := fmt.Errorf("pvc list boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).
		WithInterceptorFuncs(interceptor.Funcs{
			List: func(ctx context.Context, cl client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				if _, ok := list.(*corev1.PersistentVolumeClaimList); ok {
					return boom
				}
				return cl.List(ctx, list, opts...)
			},
		}).Build()
	_, err := (&recovery.Reconciler{Client: c}).ReconcilePodRecovery(context.Background(), h)
	if !errors.Is(err, boom) {
		t.Fatalf("err=%v", err)
	}
}

func TestReconcilePodRecovery_DeleteError(t *testing.T) {
	t.Parallel()
	scheme := testScheme()
	h := testHandle(true, nil)
	boom := fmt.Errorf("delete boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, storagePod(corev1.PodFailed)).
		WithInterceptorFuncs(interceptor.Funcs{
			Delete: func(ctx context.Context, cl client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
				if _, ok := obj.(*corev1.Pod); ok {
					return boom
				}
				return cl.Delete(ctx, obj, opts...)
			},
		}).Build()
	_, err := (&recovery.Reconciler{Client: c}).ReconcilePodRecovery(context.Background(), h)
	if err == nil || !strings.Contains(err.Error(), "bounce delete") {
		t.Fatalf("err=%v", err)
	}
}

func TestReconcilePVCReplace_GetPVCError(t *testing.T) {
	t.Parallel()
	scheme := testScheme()
	h := testHandle(false, map[string]string{meta.AnnotationPVCReplace: "data-x"})
	boom := fmt.Errorf("get pvc boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).
		WithInterceptorFuncs(interceptor.Funcs{
			Get: func(ctx context.Context, cl client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if _, ok := obj.(*corev1.PersistentVolumeClaim); ok {
					return boom
				}
				return cl.Get(ctx, key, obj, opts...)
			},
		}).Build()
	_, err := (&recovery.Reconciler{Client: c}).ReconcilePVCReplace(context.Background(), h)
	if !errors.Is(err, boom) {
		t.Fatalf("err=%v", err)
	}
}

func TestReconcilePodRecovery_BounceCooldown(t *testing.T) {
	t.Parallel()
	scheme := testScheme()
	h := testHandle(true, map[string]string{
		meta.AnnotationPodBounceAt: time.Now().UTC().Format(time.RFC3339),
	})
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, storagePod(corev1.PodFailed)).Build()
	res, err := (&recovery.Reconciler{Client: c}).ReconcilePodRecovery(context.Background(), h)
	if err != nil || res.Bounced || res.Message != "pod bounce cooldown" {
		t.Fatalf("%+v err=%v", res, err)
	}
}

func TestReconcilePodRecovery_BouncesRouterPod(t *testing.T) {
	t.Parallel()
	scheme := testScheme()
	ctx := context.Background()
	h := testHandle(true, nil)
	router := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo-router-0-0", Namespace: "ns",
			Labels: meta.BaseLabels("demo", meta.RoleRouter),
		},
		Status: corev1.PodStatus{Phase: corev1.PodFailed},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, router).Build()
	res, err := (&recovery.Reconciler{Client: c}).ReconcilePodRecovery(ctx, h)
	if err != nil || !res.Bounced {
		t.Fatalf("%+v err=%v", res, err)
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(router), &corev1.Pod{}); err == nil {
		t.Fatal("router pod should be deleted")
	}
}

func TestReconcilePVCReplace_DeletesStoragePodFirst(t *testing.T) {
	t.Parallel()
	scheme := testScheme()
	ctx := context.Background()
	h := testHandle(false, map[string]string{meta.AnnotationPVCReplace: "data-demo-storage-0-0"})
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
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "data-demo-storage-0-0", Namespace: "ns"},
		Status:     corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimBound},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, pod, pvc).Build()
	res, err := (&recovery.Reconciler{Client: c}).ReconcilePVCReplace(ctx, h)
	if err != nil || !res.InProgress {
		t.Fatalf("%+v err=%v", res, err)
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(pod), &corev1.Pod{}); err == nil {
		t.Fatal("pod should be deleted first")
	}
}

func TestReconcilePodRecovery_ListPodsError(t *testing.T) {
	t.Parallel()
	scheme := testScheme()
	h := testHandle(true, nil)
	boom := fmt.Errorf("pod list boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).
		WithInterceptorFuncs(interceptor.Funcs{
			List: func(ctx context.Context, cl client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				if _, ok := list.(*corev1.PodList); ok {
					return boom
				}
				return cl.List(ctx, list, opts...)
			},
		}).Build()
	_, err := (&recovery.Reconciler{Client: c}).ReconcilePodRecovery(context.Background(), h)
	if !errors.Is(err, boom) {
		t.Fatalf("err=%v", err)
	}
}

func TestPVCUnusable(t *testing.T) {
	t.Parallel()
	ok := &corev1.PersistentVolumeClaim{Status: corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimBound}}
	if recovery.PVCUnusable(ok) {
		t.Fatal("bound")
	}
	lost := &corev1.PersistentVolumeClaim{Status: corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimLost}}
	if !recovery.PVCUnusable(lost) {
		t.Fatal("lost")
	}
	ann := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Annotations: map[string]string{meta.AnnotationPVCUnusable: "true"}},
		Status:     corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimBound},
	}
	if !recovery.PVCUnusable(ann) {
		t.Fatal("annotated")
	}
}

// In multi-CR the replicaset controller owns PVCs, not the cluster object.
// The instance label scopes them to the cluster, so they must still be listed.
func TestListUnusablePVCs_ControlledByReplicaset(t *testing.T) {
	t.Parallel()
	h := testHandle(false, nil)
	yes := true
	lost := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name: "data-demo-storage-0-0", Namespace: "ns",
			Labels: meta.BaseLabels("demo", meta.RoleStorage),
			OwnerReferences: []metav1.OwnerReference{{
				APIVersion: "tarantool.example.org/v2alpha1", Kind: "TtReplicaset",
				Name: "demo-storage-0", UID: "uid-rs", Controller: &yes,
			}},
		},
		Status: corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimLost},
	}
	orphan := lost.DeepCopy()
	orphan.Name = "orphan"
	orphan.OwnerReferences = nil
	c := fake.NewClientBuilder().WithScheme(testScheme()).WithObjects(h.Object, lost, orphan).Build()
	names, err := (&recovery.Reconciler{Client: c}).ListUnusablePVCs(context.Background(), h)
	if err != nil || len(names) != 1 || names[0] != lost.Name {
		t.Fatalf("unusable=%v err=%v", names, err)
	}
}
