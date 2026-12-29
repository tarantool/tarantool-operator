package backup

import (
	"context"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"strings"
	"tarantool-operator/pkg/sdk/cluster"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload/meta"
	"testing"
)

func TestManager_ReconcileCreatesAndDisables(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := testHandle(func(h *cluster.Handle) {
		h.Plat.Storage.Placement.NodeSelector = map[string]string{"disk": "ssd"}
		h.Plat.Persistence.WALEnabled = true
		h.Plat.TLS.Enabled = true
		h.Plat.TLS.ExistingSecret = "tls-sec"
	})
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	m := &Manager{Client: c, Scheme: scheme}
	res, err := m.Reconcile(context.Background(), h, "jobs:tt")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Configured || res.CronJob != "demo-backup-box" {
		t.Fatalf("res=%+v", res)
	}
	var cj batchv1.CronJob
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "ns", Name: "demo-backup-box"}, &cj); err != nil {
		t.Fatal(err)
	}
	if cj.Spec.Schedule != "0 3 * * *" {
		t.Fatalf("schedule=%s", cj.Spec.Schedule)
	}
	env := map[string]string{}
	for _, e := range cj.Spec.JobTemplate.Spec.Template.Spec.Containers[0].Env {
		env[e.Name] = e.Value
	}
	if env["BUCKET"] != "bucket/path" || env["WAL_ENABLED"] != "true" || env["RETENTION_COUNT"] != "7" {
		t.Fatalf("env=%v", env)
	}
	if env["TLS_SECRET"] != "tls-sec" {
		t.Fatalf("tls env=%v", env)
	}
	var cm corev1.ConfigMap
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "ns", Name: "demo-backup-scripts"}, &cm); err != nil {
		t.Fatal(err)
	}
	if cm.Data["backup-box.sh"] == "" {
		t.Fatal("scripts cm")
	}

	h.Ops.Backup.Enabled = false
	res, err = m.Reconcile(context.Background(), h, "jobs:tt")
	if err != nil {
		t.Fatal(err)
	}
	if res.Configured {
		t.Fatal("disabled")
	}
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "ns", Name: "demo-backup-box"}, &batchv1.CronJob{}); err == nil {
		t.Fatal("cronjob should be deleted")
	}
}

func TestManager_ReconcileValidationErrors(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	base := testHandle()
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(base.Object).Build()
	m := &Manager{Client: c, Scheme: scheme}

	h := testHandle(func(h *cluster.Handle) { h.Ops.Backup.Destination = "  " })
	if _, err := m.Reconcile(context.Background(), h, "jobs:1"); err == nil || !strings.Contains(err.Error(), "destination") {
		t.Fatalf("dest err=%v", err)
	}
	h = testHandle(func(h *cluster.Handle) { h.Ops.Backup.S3SecretRef = "" })
	if _, err := m.Reconcile(context.Background(), h, "jobs:1"); err == nil || !strings.Contains(err.Error(), "s3SecretRef") {
		t.Fatalf("s3 err=%v", err)
	}
	h = testHandle(func(h *cluster.Handle) { h.Plat.Topology.StorageShards = 0 })
	if _, err := m.Reconcile(context.Background(), h, "jobs:1"); err == nil || !strings.Contains(err.Error(), "config.groups.storages") {
		t.Fatalf("topology err=%v", err)
	}
	if _, err := m.Reconcile(context.Background(), testHandle(), ""); err == nil || !strings.Contains(err.Error(), "jobs image") {
		t.Fatalf("image err=%v", err)
	}
}

func TestManager_RemovesLegacyModes(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := testHandle()
	legacy := &batchv1.CronJob{ObjectMeta: metav1.ObjectMeta{Name: "demo-backup-hot-memtx", Namespace: "ns"}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, legacy).Build()
	m := &Manager{Client: c, Scheme: scheme}
	if _, err := m.Reconcile(context.Background(), h, "jobs:1"); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "ns", Name: "demo-backup-hot-memtx"}, &batchv1.CronJob{}); err == nil {
		t.Fatal("legacy cronjob removed")
	}
}

func TestObserveAndModeCronJobName(t *testing.T) {
	t.Parallel()
	h := testHandle()
	if Observe(nil).Configured {
		t.Fatal("nil handle")
	}
	h.Ops.Backup.Enabled = false
	if Observe(h).Configured {
		t.Fatal("disabled")
	}
	h.Ops.Backup.Enabled = true
	if !Observe(h).Configured || ModeCronJobName(h, ModeBox) != "demo-backup-box" {
		t.Fatal("enabled observe")
	}
}

func TestManager_SchemeError(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := testHandle()
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	m := &Manager{Client: c, Scheme: runtime.NewScheme()}
	if _, err := m.Reconcile(context.Background(), h, "jobs:1"); err == nil {
		t.Fatal("expected SetControllerReference error")
	}
}

func TestManager_AppendOpsTLS_ExistingSecretOnly(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := testHandle(func(h *cluster.Handle) {
		h.Plat.TLS.Enabled = false
		h.Plat.TLS.ExistingSecret = "byo-tls"
	})
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	m := &Manager{Client: c, Scheme: scheme}
	if _, err := m.Reconcile(context.Background(), h, "jobs:1"); err != nil {
		t.Fatal(err)
	}
	var cj batchv1.CronJob
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "ns", Name: "demo-backup-box"}, &cj); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range cj.Spec.JobTemplate.Spec.Template.Spec.Containers[0].Env {
		if e.Name == "TLS_SECRET" && e.Value == "byo-tls" {
			found = true
		}
	}
	if !found {
		t.Fatal("TLS_SECRET from existing secret")
	}
}

func TestManager_DeleteNamedSkipsEmpty(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := testHandle()
	h.Ops.Backup.Enabled = false
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	if _, err := (&Manager{Client: c, Scheme: scheme}).Reconcile(context.Background(), h, "jobs:1"); err != nil {
		t.Fatal(err)
	}
}

func TestBackupSpecRetentionDefaultSchedule(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := testHandle(func(h *cluster.Handle) {
		h.Ops.Backup.Schedule = ""
		h.Ops.Backup.Retention = 0
	})
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	if _, err := (&Manager{Client: c, Scheme: scheme}).Reconcile(context.Background(), h, "jobs:1"); err != nil {
		t.Fatal(err)
	}
	var cj batchv1.CronJob
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "ns", Name: "demo-backup-box"}, &cj); err != nil {
		t.Fatal(err)
	}
	if cj.Spec.Schedule != "0 2 * * *" {
		t.Fatalf("default schedule=%s", cj.Spec.Schedule)
	}
	_ = sdktypes.BackupSpec{}
}

func TestModeRuntimeFor_BoxOnly(t *testing.T) {
	t.Parallel()
	spec := sdktypes.BackupSpec{Schedule: "0 2 * * *", Retention: 3}
	if rt := modeRuntimeFor(spec, ModeBox); rt.jobKind != "backup-box" || rt.schedule != spec.Schedule {
		t.Fatalf("box: %+v", rt)
	}
	if rt := modeRuntimeFor(spec, legacyModeHotMemtx); rt.jobKind != "backup-hot-memtx" {
		t.Fatalf("legacy hot: %+v", rt)
	}
}

func TestObserve_PlatformSpec(t *testing.T) {
	t.Parallel()
	obj := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "ns"}}
	h := &cluster.Handle{Object: obj, Plat: sdktypes.PlatformSpec{}}
	if Observe(h).Configured {
		t.Fatal("disabled")
	}
	h.Ops.Backup.Enabled = true
	if !Observe(h).Configured {
		t.Fatal("enabled")
	}
	if got := ModeCronJobName(h, ModeBox); got != "demo-backup-box" {
		t.Fatalf("name=%q", got)
	}
}

func testScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(s)
	_ = batchv1.AddToScheme(s)
	return s
}

func testOwner(name, ns string, gen int64, anns map[string]string) client.Object {
	return &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name: name, Namespace: ns, UID: "uid-1", Generation: gen,
			Labels:      map[string]string{meta.InstanceKey: name},
			Annotations: anns,
		},
	}
}

func testHandle(opts ...func(*cluster.Handle)) *cluster.Handle {
	h := &cluster.Handle{
		Object: testOwner("demo", "ns", 1, nil),
		Plat: sdktypes.PlatformSpec{
			Topology: sdktypes.TopologySpec{StorageShards: 1, StorageReplicas: 1},
		},
		Ops: sdktypes.OpsDesire{
			Backup: sdktypes.BackupSpec{
				Enabled:     true,
				Destination: "s3://bucket/path",
				S3SecretRef: "s3-creds",
				Schedule:    "0 3 * * *",
				Retention:   7,
			},
		},
		Labels: meta.DefaultLabelScheme(),
	}
	for _, o := range opts {
		o(h)
	}
	return h
}

func runningStoragePod() *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "storages-001-0", Namespace: "ns"},
		Status:     corev1.PodStatus{Phase: corev1.PodRunning},
	}
}

func restoreCredsHandle(gen int64, anns map[string]string) *cluster.Handle {
	if anns == nil {
		anns = map[string]string{}
	}
	return &cluster.Handle{
		Object: testOwner("demo", "ns", gen, anns),
		Plat: sdktypes.PlatformSpec{
			Credentials: sdktypes.CredentialsRuntime{
				ClientUser: "appuser",
				ExtraUsers: []sdktypes.CredentialUser{{
					Name:               "warehouse",
					PasswordSecretName: "wh-sec",
				}},
			},
		},
		Labels: meta.DefaultLabelScheme(),
	}
}

func restoreDoneAnns(fp string) map[string]string {
	return map[string]string{AnnotationRestoreDone: fp}
}
