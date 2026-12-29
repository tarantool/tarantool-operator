package jobs_test

import (
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/jobs"
	"tarantool-operator/pkg/sdk/platform"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

func testHandle(name string) *cluster.Handle {
	obj := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "ns",
			UID:       "uid-1",
			Labels: map[string]string{
				"app.kubernetes.io/instance": name,
			},
		},
	}
	return &cluster.Handle{
		Object: obj,
		Labels: sdktypes.LabelScheme{
			AppNameKey:  "app.kubernetes.io/name",
			AppNameVal:  "tarantool",
			InstanceKey: "app.kubernetes.io/instance",
		},
	}
}

func TestLabels(t *testing.T) {
	t.Parallel()
	h := testHandle("demo")
	got := jobs.Labels(h, "backup")
	if got["app.kubernetes.io/name"] != "tarantool" {
		t.Fatalf("app name=%q", got["app.kubernetes.io/name"])
	}
	if got["app.kubernetes.io/instance"] != "demo" {
		t.Fatalf("instance=%q", got["app.kubernetes.io/instance"])
	}
	if got[platform.AnnJob] != "backup" {
		t.Fatalf("job kind=%q", got[platform.AnnJob])
	}
}

func TestServiceAccountName(t *testing.T) {
	t.Parallel()
	h := testHandle("demo")
	if got := jobs.ServiceAccountName(h.Object); got != "demo-jobs" {
		t.Fatalf("default SA=%q", got)
	}
	h.Object.SetAnnotations(map[string]string{
		jobs.AnnotationJobsServiceAccount: "custom-jobs-sa",
	})
	if got := jobs.ServiceAccountName(h.Object); got != "custom-jobs-sa" {
		t.Fatalf("annotated SA=%q", got)
	}
	h.Object.SetAnnotations(map[string]string{
		"legacy.example/jobs-serviceaccount": "legacy-jobs-sa",
	})
	if got := jobs.ServiceAccountName(h.Object); got != "legacy-jobs-sa" {
		t.Fatalf("legacy suffix SA=%q", got)
	}
	h.Object.SetAnnotations(map[string]string{
		jobs.AnnotationJobsServiceAccount: "",
	})
	if got := jobs.ServiceAccountName(h.Object); got != "demo-jobs" {
		t.Fatalf("empty annotation SA=%q", got)
	}
}

func TestCredentialEnv(t *testing.T) {
	t.Parallel()
	h := testHandle("demo")
	env := jobs.CredentialEnv(h)
	wantSecret := "demo-tarantool-credentials" // #nosec G101 -- test fixture secret name
	wantKeys := map[string]string{
		"ROUTER_URI":  "routerUri",
		"TT_USER":     "username",
		"TT_PASSWORD": "password", // #nosec G101 -- secret key name, not a credential
	}
	for _, e := range env {
		key, ok := wantKeys[e.Name]
		if !ok {
			continue
		}
		if e.ValueFrom == nil || e.ValueFrom.SecretKeyRef == nil {
			t.Fatalf("%s: missing secret ref", e.Name)
		}
		ref := e.ValueFrom.SecretKeyRef
		if ref.Name != wantSecret || ref.Key != key {
			t.Fatalf("%s: secret=%q key=%q", e.Name, ref.Name, ref.Key)
		}
		delete(wantKeys, e.Name)
	}
	if len(wantKeys) != 0 {
		t.Fatalf("missing env: %v", wantKeys)
	}
	literals := map[string]string{}
	for _, e := range env {
		if e.ValueFrom == nil {
			literals[e.Name] = e.Value
		}
	}
	if literals["ATTEMPTS"] != "30" || literals["TIMEOUT"] != "60" || literals["SLEEP_SEC"] != "10" {
		t.Fatalf("literals=%v", literals)
	}
}

func TestPodMemberVolumes(t *testing.T) {
	t.Parallel()
	vols, mounts := jobs.PodMemberVolumes("demo-storage-1-0", 1, 0, true)
	if len(vols) != 2 || len(mounts) != 2 {
		t.Fatalf("vols=%d mounts=%d", len(vols), len(mounts))
	}
	if vols[0].PersistentVolumeClaim.ClaimName != "data-demo-storage-1-0" {
		t.Fatalf("data claim=%v", vols[0].PersistentVolumeClaim)
	}
	if vols[1].PersistentVolumeClaim.ClaimName != "wal-demo-storage-1-0" {
		t.Fatalf("wal claim=%v", vols[1].PersistentVolumeClaim)
	}
	if mounts[0].MountPath != "/mnt/storage-1-0/data" || mounts[1].MountPath != "/mnt/storage-1-0/wal" {
		t.Fatalf("mounts=%v", mounts)
	}
}

func TestNewTTJob(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = batchv1.AddToScheme(scheme)

	h := testHandle("demo")
	h.Object.SetAnnotations(map[string]string{
		jobs.AnnotationJobsServiceAccount: "jobs-sa",
	})
	h.Plat.Storage.Placement.NodeSelector = map[string]string{"disk": "ssd"}
	job, err := jobs.NewTTJob(h, scheme, "demo-bootstrap", "img:tt", "bootstrap", "echo ok")
	if err != nil {
		t.Fatal(err)
	}
	if job.Name != "demo-bootstrap" || job.Namespace != "ns" {
		t.Fatalf("meta=%s/%s", job.Namespace, job.Name)
	}
	if job.Labels[platform.AnnJob] != "bootstrap" {
		t.Fatalf("labels=%v", job.Labels)
	}
	if job.Spec.TTLSecondsAfterFinished == nil || *job.Spec.TTLSecondsAfterFinished != jobs.TTLAfterFinished {
		t.Fatalf("ttl=%v want %d", job.Spec.TTLSecondsAfterFinished, jobs.TTLAfterFinished)
	}
	spec := job.Spec.Template.Spec
	if spec.ServiceAccountName != "jobs-sa" {
		t.Fatalf("SA=%q", spec.ServiceAccountName)
	}
	if spec.RestartPolicy != corev1.RestartPolicyNever {
		t.Fatalf("restart=%s", spec.RestartPolicy)
	}
	if len(spec.Containers) != 1 {
		t.Fatalf("containers=%d", len(spec.Containers))
	}
	ct := spec.Containers[0]
	if ct.Name != "bootstrap" || ct.Image != "img:tt" {
		t.Fatalf("container=%+v", ct)
	}
	if len(ct.Command) != 3 || ct.Command[2] != "echo ok" {
		t.Fatalf("command=%v", ct.Command)
	}
	foundUser := false
	for _, e := range ct.Env {
		if e.Name == "TT_USER" && e.ValueFrom != nil && e.ValueFrom.SecretKeyRef != nil {
			foundUser = true
		}
	}
	if !foundUser {
		t.Fatal("expected credential env on job container")
	}
	if len(job.OwnerReferences) != 1 || job.OwnerReferences[0].Name != "demo" {
		t.Fatalf("owners=%v", job.OwnerReferences)
	}
	if spec.NodeSelector["disk"] != "ssd" {
		t.Fatalf("expected storage scheduling on ops job, got %v", spec.NodeSelector)
	}
	if len(spec.Volumes) != 0 {
		t.Fatalf("expected no TLS volumes without tls.spec, got %v", spec.Volumes)
	}
}

func TestNewTTJob_MountsTLS(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = batchv1.AddToScheme(scheme)

	h := testHandle("demo")
	h.Plat.TLS.Enabled = true
	job, err := jobs.NewTTJob(h, scheme, "demo-bootstrap", "img:tt", "bootstrap", "echo ok")
	if err != nil {
		t.Fatal(err)
	}
	spec := job.Spec.Template.Spec
	if len(spec.Volumes) != 1 || spec.Volumes[0].Secret == nil || spec.Volumes[0].Secret.SecretName != "demo-tls-certificate" {
		t.Fatalf("volumes=%v", spec.Volumes)
	}
}

func TestNewTTJob_MountsTLS_BYO(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = batchv1.AddToScheme(scheme)

	h := testHandle("demo")
	//nolint:gosec // test fixture TLS secret name
	h.Plat.TLS = sdktypes.TLSSpec{Enabled: true, ExistingSecret: "demo-tls-certificate"}
	job, err := jobs.NewTTJob(h, scheme, "demo-bootstrap", "img:tt", "bootstrap", "echo ok")
	if err != nil {
		t.Fatal(err)
	}
	spec := job.Spec.Template.Spec
	if len(spec.Volumes) != 1 || spec.Volumes[0].Secret == nil || spec.Volumes[0].Secret.SecretName != "demo-tls-certificate" {
		t.Fatalf("volumes=%v", spec.Volumes)
	}
	ct := spec.Containers[0]
	if len(ct.VolumeMounts) != 1 || ct.VolumeMounts[0].MountPath != "/etc/tarantool/tls" {
		t.Fatalf("mounts=%v", ct.VolumeMounts)
	}
	found := map[string]bool{}
	for _, e := range ct.Env {
		if e.Name == "TT_SSL_CA" || e.Name == "TT_SSL_CERT" || e.Name == "TT_SSL_KEY" {
			found[e.Name] = true
		}
	}
	if !found["TT_SSL_CA"] || !found["TT_SSL_CERT"] || !found["TT_SSL_KEY"] {
		t.Fatalf("missing TT_SSL_* env: %v", ct.Env)
	}
}

func TestNewTTJobOwnerRefError(t *testing.T) {
	t.Parallel()
	h := testHandle("demo")
	if _, err := jobs.NewTTJob(h, runtime.NewScheme(), "n", "img", "k", "s"); err == nil {
		t.Fatal("expected owner-ref error without owner GVK in scheme")
	}
}

func TestAppendOpsTLS_ExistingSecretAndHasEnv(t *testing.T) {
	t.Parallel()
	h := testHandle("demo")
	h.Plat.TLS = sdktypes.TLSSpec{
		Enabled:        true,
		ExistingSecret: "byo-tls",
		MountPath:      "/custom/tls",
	}
	env := jobs.CredentialEnv(h)
	foundCA := false
	for _, e := range env {
		if e.Name == "TT_SSL_CA" && e.Value == "/custom/tls/ca.crt" {
			foundCA = true
		}
	}
	if !foundCA {
		t.Fatalf("cred env tls=%v", env)
	}
	vols, mounts, out := jobs.AppendOpsTLS(h, nil, nil, env)
	if len(vols) != 1 || vols[0].Secret == nil || vols[0].Secret.SecretName != "byo-tls" {
		t.Fatalf("vols=%+v", vols)
	}
	if len(mounts) != 1 || mounts[0].MountPath != "/custom/tls" {
		t.Fatalf("mounts=%+v", mounts)
	}
	foundSecret := false
	for _, e := range out {
		if e.Name == "TLS_SECRET" && e.Value == "byo-tls" {
			foundSecret = true
		}
	}
	if !foundSecret {
		t.Fatalf("missing TLS_SECRET in env=%v", out)
	}
	if len(out) != len(env)+1 {
		t.Fatalf("env size %d → %d (want +TLS_SECRET)", len(env), len(out))
	}
	_, _, out2 := jobs.AppendOpsTLS(h, nil, nil, nil)
	if len(out2) != 4 {
		t.Fatalf("fresh ssl env=%d want 4 (TT_SSL_* + TLS_SECRET)", len(out2))
	}
}
