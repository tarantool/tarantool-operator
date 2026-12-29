package workload

import (
	"context"
	"fmt"
	"testing"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/config"
	sdktypes "tarantool-operator/pkg/sdk/types"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

// Merged from helpers_cover_test.go
func fakeClient(t *testing.T) client.Client {
	t.Helper()
	s := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(s)
	return fake.NewClientBuilder().WithScheme(s).Build()
}

func TestSpecAndResources_NilGuards(t *testing.T) {
	t.Parallel()
	if storageVolumeSize(nil) != DefaultDataSize || storageStorageClass(nil) != "" {
		t.Fatal("storage nil")
	}
	if storageResources(nil).Requests != nil || routerResources(nil).Requests != nil {
		t.Fatal("nil resource reqs")
	}
	h := &cluster.Handle{
		Object: &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "ns"}},
		Plat: sdktypes.PlatformSpec{
			Storage: sdktypes.RolePodSpec{Resources: corev1.ResourceRequirements{
				Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("1")},
			}},
			Router: sdktypes.RolePodSpec{Resources: corev1.ResourceRequirements{
				Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("2")},
			}},
		},
	}
	if q := storageResources(h).Requests[corev1.ResourceCPU]; q.Cmp(resource.MustParse("1")) != 0 {
		t.Fatal("stor", q.String())
	}
	if q := routerResources(h).Requests[corev1.ResourceCPU]; q.Cmp(resource.MustParse("2")) != 0 {
		t.Fatal("router", q.String())
	}
}

func TestApplyTrustBundleAndWorkloadsFP(t *testing.T) {
	t.Parallel()
	pod := &corev1.Pod{}
	applyTrustBundleAnnotation(nil, "x")
	applyTrustBundleAnnotation(pod, "fp1")
	if pod.Annotations[AnnotationTrustBundle] != "fp1" {
		t.Fatal("trust ann")
	}
	applyInstanceWorkloadsFP(nil, "fp")
	applyInstanceWorkloadsFP(pod, "")
	applyInstanceWorkloadsFP(pod, "wf1")
	if pod.Annotations[AnnotationInstanceWorkloadsFP] != "wf1" {
		t.Fatal("wf fp")
	}
}

func TestContainerResourcesNeedRecreate(t *testing.T) {
	t.Parallel()
	want := corev1.ResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("1")}}
	pod := &corev1.Pod{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "tarantool", Resources: want}}}}
	if containerResourcesNeedRecreate(pod, "tarantool", want) {
		t.Fatal("match")
	}
	if !containerResourcesNeedRecreate(pod, "missing", want) {
		t.Fatal("missing container")
	}
	if containerResourcesNeedRecreate(nil, "tarantool", want) {
		t.Fatal("nil pod")
	}
}

func TestApplyPVCRetention_IncompleteLabels(t *testing.T) {
	t.Parallel()
	obj := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "ns"}}
	if err := ApplyPVCRetentionOnDelete(context.Background(), fakeClient(t), obj, PVCRetentionRetain, RetentionLabels{}); err == nil {
		t.Fatal("labels required")
	}
}

func coverHandleOpts(h *cluster.Handle) {
	h.Plat.Images = sdktypes.ImagesSpec{App: "app:1"}
	h.Plat.Persistence.WALEnabled = true
	h.Plat.Persistence.WALSize = "2Gi"
	h.Plat.Persistence.WALStorageClass = "wal-sc"
	h.Plat.Persistence.Size = "8Gi"
	h.Plat.Persistence.StorageClassName = "sc"
	h.Plat.Storage = sdktypes.RolePodSpec{Resources: corev1.ResourceRequirements{
		Requests: corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("128Mi")},
	}, TemplateAnnotations: map[string]string{"stor-ann": "1"}}
	h.Plat.Router = sdktypes.RolePodSpec{Resources: corev1.ResourceRequirements{
		Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("10m")},
	}}
	h.Plat.TLS = sdktypes.TLSSpec{Enabled: true}
	h.Plat.Credentials.ClientSecretName = "custom-pwd"
	h.Plat.Credentials.ClientSecretKey = "password"
}

func TestWorkloadsFingerprint_FullDigest(t *testing.T) {
	t.Parallel()
	h := testHandle(coverHandleOpts)
	fp := WorkloadsFingerprint(h, "im:default")
	if fp == "" || !containsAll(fp, "img=", "wal=", "data=", "walVol=", "storRes=", "rtrRes=", "tls=", "pwd=custom-pwd", "im=im:default") {
		t.Fatalf("fp=%q", fp)
	}
	h.Plat.Credentials.ClientSecretName = ""
	if fp := WorkloadsFingerprint(h, ""); !contains(fp, "pwd=demo-tarantool-credentials") {
		t.Fatalf("default pwd secret: %q", fp)
	}
}

func TestAppPodRecreateReason_AllBranches(t *testing.T) {
	t.Parallel()
	h := testHandle(coverHandleOpts)
	h.Plat.TrustBundle.AutoReload = true
	wantTrust := "demo-ca:abc"
	wantRes := storageResources(h)
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "demo-storage-0-0", Annotations: map[string]string{
			AnnotationTrustBundle: wantTrust,
		}},
		Spec: corev1.PodSpec{
			SecurityContext: appPodSecurityContext(h),
			Hostname:        "demo-storage-0-0",
			Subdomain:       "demo-storage-0",
			Containers: []corev1.Container{{
				Name: "tarantool", Resources: wantRes,
			}},
		},
	}
	if r := appPodRecreateReason(pod, h, wantTrust, pod.Spec.Hostname, pod.Spec.Subdomain, wantRes, appPodSecurityContext(h), ""); r != "central-config" {
		t.Fatalf("central-config: %q", r)
	}
	pod.Spec.Containers[0].Env = append(pod.Spec.Containers[0].Env, CredentialEnv(h)...)
	pod.Annotations[AnnotationTrustBundle] = "stale"
	if r := appPodRecreateReason(pod, h, wantTrust, pod.Spec.Hostname, pod.Spec.Subdomain, wantRes, appPodSecurityContext(h), ""); r != recreateReasonTrustBundle {
		t.Fatalf("trust: %q", r)
	}
	pod.Annotations[AnnotationTrustBundle] = wantTrust
	pod.Spec.SecurityContext = nil
	if r := appPodRecreateReason(pod, h, wantTrust, pod.Spec.Hostname, pod.Spec.Subdomain, wantRes, appPodSecurityContext(h), ""); r != "podSecurityContext" {
		t.Fatalf("podSecurityContext: %q", r)
	}
	pod.Spec.SecurityContext = appPodSecurityContext(h)
	pod.Spec.Containers[0].Resources = corev1.ResourceRequirements{}
	if r := appPodRecreateReason(pod, h, wantTrust, pod.Spec.Hostname, pod.Spec.Subdomain, wantRes, appPodSecurityContext(h), ""); r != "resources" {
		t.Fatalf("resources: %q", r)
	}
	pod.Spec.Containers[0].Resources = wantRes
	pod.Spec.Subdomain = "wrong"
	if r := appPodRecreateReason(pod, h, wantTrust, pod.Spec.Hostname, "demo-storage-0", wantRes, appPodSecurityContext(h), ""); r != "dns" {
		t.Fatalf("dns: %q", r)
	}
}

func containsAll(s string, parts ...string) bool {
	for _, p := range parts {
		if !contains(s, p) {
			return false
		}
	}
	return true
}

func contains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexSub(s, sub))
}

func indexSub(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestResolveImage(t *testing.T) {
	t.Parallel()
	if got := resolveImage(testHandle()); got == "" {
		t.Fatal("default image empty")
	}
	h := testHandle()
	h.Plat.Images.App = "registry.example/tdb:1.0"
	if got := resolveImage(h); got != "registry.example/tdb:1.0" {
		t.Fatalf("got=%s", got)
	}
	h.Plat.Images.App = "quay.io/org/tdb:1.0"
	if got := resolveImage(h); got != "quay.io/org/tdb:1.0" {
		t.Fatalf("full repo got=%s", got)
	}
}

func TestResolveJobsImagePaths(t *testing.T) {
	t.Parallel()
	h := testHandle()
	if got := ResolveJobsImage(h, "fallback:1"); got != "fallback:1" {
		t.Fatalf("fallback=%s", got)
	}
	h.Plat.Images.Jobs = "spec-jobs:2"
	if got := ResolveJobsImage(h, "fallback:1"); got != "spec-jobs:2" {
		t.Fatalf("spec=%s", got)
	}
	h.Object.SetAnnotations(map[string]string{config.AnnotationJobsImage: "ann-jobs:3"})
	if got := ResolveJobsImage(h, "fallback:1"); got != "ann-jobs:3" {
		t.Fatalf("ann=%s", got)
	}
	h2 := testHandle()
	if got := ResolveJobsImage(h2, ""); got != "" {
		t.Fatalf("empty fallback must stay empty (no hardcoded default), got=%q", got)
	}
}

func TestResolveClientPassword_DefaultKeyAndMissing(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := testHandle()
	h.Plat.Credentials.ClientSecretName = "pw"
	h.Plat.Credentials.ClientSecretKey = ""
	sec := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "pw", Namespace: "ns"},
		Data:       map[string][]byte{"password": []byte("x")},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, sec).Build()
	got, err := ResolveClientPassword(context.Background(), c, h)
	if err != nil || got != "x" {
		t.Fatalf("got=%q err=%v", got, err)
	}
	sec.Data = map[string][]byte{"other": []byte("y")}
	if err := c.Update(context.Background(), sec); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveClientPassword(context.Background(), c, h); err == nil {
		t.Fatal("expected missing key error")
	}
}

func TestAppendTrustBundle_GetError(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := testHandle()
	boom := fmt.Errorf("secret get boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).
		WithInterceptorFuncs(interceptor.Funcs{
			Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if key.Name == TrustBundleSecretName(h) {
					return boom
				}
				return c.Get(ctx, key, obj, opts...)
			},
		}).Build()
	_, _, _, err := AppendTrustBundle(context.Background(), c, h, nil, nil, nil)
	if err == nil {
		t.Fatal("expected trust bundle get error")
	}
}
