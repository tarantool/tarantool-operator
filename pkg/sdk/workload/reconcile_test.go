package workload

import (
	"context"
	"fmt"
	"testing"

	"tarantool-operator/pkg/sdk/cluster"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload/meta"

	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestReconcilePDBs_AlreadyExists(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := testHandle()
	existing := &policyv1.PodDisruptionBudget{
		ObjectMeta: metav1.ObjectMeta{Name: "demo-storage-pdb", Namespace: "ns"},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, existing).Build()
	r := &Reconciler{Client: c, Scheme: scheme}
	if err := r.ReconcilePDBs(context.Background(), h); err != nil {
		t.Fatal(err)
	}
}

func TestListUnusablePVCs_AnnotatedOwned(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := testHandle()
	trueVal := true
	owner := []metav1.OwnerReference{{
		APIVersion: "v1", Kind: "ConfigMap", Name: h.Name(), UID: h.Object.GetUID(), Controller: &trueVal,
	}}
	annotated := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name: "data-bad", Namespace: "ns",
			Labels: map[string]string{
				meta.AppNameKey: meta.AppNameVal, meta.InstanceKey: "demo",
			},
			Annotations:     map[string]string{meta.AnnotationPVCUnusable: "true"},
			OwnerReferences: owner,
		},
		Status: corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimBound},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, annotated).Build()
	r := &Reconciler{Client: c, Scheme: scheme}
	list, err := r.ListUnusablePVCs(context.Background(), h)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0] != "data-bad" {
		t.Fatalf("list=%v", list)
	}
}

func TestResolveJobsImage_DefaultWithoutRegistry(t *testing.T) {
	t.Parallel()
	got := ResolveJobsImage(testHandle(), "")
	if got != "" {
		t.Fatalf("want empty without operator fallback, got=%q", got)
	}
}

func TestReconcileCredentials_SchemeError(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := testHandle()
	cred := withClientSecret(h)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, cred).Build()
	r := &Reconciler{Client: c, Scheme: runtime.NewScheme()}
	if err := r.ReconcileCredentials(context.Background(), h); err == nil {
		t.Fatal("expected scheme error")
	}
}

func TestListUnusablePVCs_ListError(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := testHandle()
	boom := fmt.Errorf("list boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).
		WithInterceptorFuncs(interceptor.Funcs{
			List: func(ctx context.Context, cl client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				return boom
			},
		}).Build()
	r := &Reconciler{Client: c, Scheme: scheme}
	if _, err := r.ListUnusablePVCs(context.Background(), h); err == nil {
		t.Fatal("expected list error")
	}
}

func TestReconcilePDBs_RouterAndSchemeErrors(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := testHandle()
	h.Plat.Topology.RouterShards, h.Plat.Topology.RouterReplicas = 1, 1
	h.Plat.Topology.RouterEnabled, h.Plat.RouterEnabled = true, true
	boom := fmt.Errorf("router pdb boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).
		WithInterceptorFuncs(interceptor.Funcs{
			Create: func(ctx context.Context, cl client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
				if pdb, ok := obj.(*policyv1.PodDisruptionBudget); ok && pdb.Name == "demo-router-pdb" {
					return boom
				}
				return cl.Create(ctx, obj, opts...)
			},
		}).Build()
	r := &Reconciler{Client: c, Scheme: scheme}
	if err := r.ReconcilePDBs(context.Background(), h); err == nil {
		t.Fatal("expected router pdb error")
	}

	r2 := &Reconciler{Client: c, Scheme: runtime.NewScheme()}
	if err := r2.ReconcilePDBs(context.Background(), h); err == nil {
		t.Fatal("expected pdb scheme error")
	}
}

func lookupHandle() *cluster.Handle {
	obj := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "ns", UID: "uid-1"}}
	return &cluster.Handle{
		Object: obj,
		Plat: sdktypes.PlatformSpec{
			Images: sdktypes.ImagesSpec{App: "app:1"},
			Storage: sdktypes.RolePodSpec{Resources: corev1.ResourceRequirements{
				Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("100m")},
			}},
		},
		Labels: meta.DefaultLabelScheme(),
	}
}

func TestLookupAppPod_BudgetExhausted(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	h := lookupHandle()
	trueVal := true
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo-storage-0-0", Namespace: "ns",
			OwnerReferences: []metav1.OwnerReference{{
				APIVersion: "v1", Kind: "ConfigMap", Name: "demo", UID: "uid-1", Controller: &trueVal,
			}},
			Labels: meta.BaseLabels("demo", meta.RoleStorage),
		},
		Spec: corev1.PodSpec{
			Hostname:  "demo-storage-0-0",
			Subdomain: "demo-storage-0",
			Containers: []corev1.Container{{
				Name: "tarantool", Image: "app:1",
				Resources: corev1.ResourceRequirements{},
			}},
		},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, pod).Build()
	r := &Reconciler{Client: c, Scheme: scheme, MaxPodDeletesPerReconcile: 1}
	r.podDeletes = 1
	r.WorkloadsIncomplete = true
	got, err := r.lookupAppPod(context.Background(), h, pod.Name, pod.Name, "demo-storage-0", pod, "", appPodSecurityContext(h), r.allowPodDelete)
	if err != nil || got == nil || got.Name != pod.Name {
		t.Fatalf("budget keeps pod: %v err=%v", got, err)
	}
}

func TestReconcilePDBs_CreatesStorageAndRouter(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := testHandle()
	h.Plat.Topology.RouterShards, h.Plat.Topology.RouterReplicas = 1, 1
	h.Plat.Topology.RouterEnabled, h.Plat.RouterEnabled = true, true
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	r := &Reconciler{Client: c, Scheme: scheme}

	if err := r.ReconcilePDBs(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	var storagePDB, routerPDB policyv1.PodDisruptionBudget
	if err := c.Get(context.Background(), types.NamespacedName{Name: "demo-storage-pdb", Namespace: "ns"}, &storagePDB); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(context.Background(), types.NamespacedName{Name: "demo-router-pdb", Namespace: "ns"}, &routerPDB); err != nil {
		t.Fatal(err)
	}
}

func TestAllowStorageScaleDown(t *testing.T) {
	t.Parallel()
	h := testHandle()
	h.Plat.ScaleDownPolicy = ""
	if AllowStorageScaleDown(h) {
		t.Fatal("default forbid")
	}
	h.Plat.ScaleDownPolicy = meta.ScaleDownPolicyForce
	if !AllowStorageScaleDown(h) {
		t.Fatal("Force should allow")
	}
	h2 := testHandle()
	h2.Object.SetAnnotations(map[string]string{meta.AnnotationAllowScaleDown: "true"})
	if !AllowStorageScaleDown(h2) {
		t.Fatal("annotation should allow")
	}
}

func TestListUnusablePVCs_LostAndOwned(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)

	h := testHandle()
	trueVal := true
	owner := []metav1.OwnerReference{{
		APIVersion: "v1", Kind: "ConfigMap", Name: h.Name(), UID: h.Object.GetUID(), Controller: &trueVal,
	}}
	lost := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name: "data-lost", Namespace: "ns",
			Labels: map[string]string{
				meta.AppNameKey: meta.AppNameVal, meta.InstanceKey: "demo",
			},
			OwnerReferences: owner,
		},
		Status: corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimLost},
	}
	ok := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name: "data-ok", Namespace: "ns",
			Labels: map[string]string{
				meta.AppNameKey: meta.AppNameVal, meta.InstanceKey: "demo",
			},
			OwnerReferences: owner,
		},
		Status: corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimBound},
	}
	foreign := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name: "data-foreign", Namespace: "ns",
			Labels: map[string]string{
				meta.AppNameKey: meta.AppNameVal, meta.InstanceKey: "demo",
			},
			Annotations: map[string]string{meta.AnnotationPVCUnusable: "true"},
		},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, lost, ok, foreign).Build()
	r := &Reconciler{Client: c, Scheme: scheme}
	list, err := r.ListUnusablePVCs(context.Background(), h)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0] != "data-lost" {
		t.Fatalf("list=%v", list)
	}
}
