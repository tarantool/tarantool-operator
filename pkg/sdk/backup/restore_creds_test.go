package backup

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

func TestReconcileRestoreCreds_Flow(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)

	t.Run("skip without restore", func(t *testing.T) {
		h := restoreCredsHandle(1, nil)
		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
		inProgress, err := ReconcileRestoreCreds(context.Background(), c, scheme, h, "img:tt")
		if err != nil || inProgress {
			t.Fatalf("skip: inProgress=%v err=%v", inProgress, err)
		}
	})

	t.Run("skip when done", func(t *testing.T) {
		h := restoreCredsHandle(2, map[string]string{
			AnnotationRestoreDone:      "fp1",
			AnnotationRestoreCredsDone: "fp1",
		})
		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
		inProgress, err := ReconcileRestoreCreds(context.Background(), c, scheme, h, "img:tt")
		if err != nil || inProgress {
			t.Fatalf("done: inProgress=%v err=%v", inProgress, err)
		}
	})

	t.Run("requires image", func(t *testing.T) {
		h := restoreCredsHandle(2, restoreDoneAnns("fp1"))
		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
		_, err := ReconcileRestoreCreds(context.Background(), c, scheme, h, "  ")
		if err == nil || !strings.Contains(err.Error(), "jobs image") {
			t.Fatalf("image err=%v", err)
		}
	})

	t.Run("waits for storage pod", func(t *testing.T) {
		h := restoreCredsHandle(2, restoreDoneAnns("fp1"))
		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
		inProgress, err := ReconcileRestoreCreds(context.Background(), c, scheme, h, "img:tt")
		if err != nil || !inProgress {
			t.Fatalf("wait storage: inProgress=%v err=%v", inProgress, err)
		}
	})

	t.Run("creates job", func(t *testing.T) {
		h := restoreCredsHandle(3, restoreDoneAnns("fp2"))
		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, runningStoragePod()).Build()
		inProgress, err := ReconcileRestoreCreds(context.Background(), c, scheme, h, "img:tt")
		if err != nil || !inProgress {
			t.Fatalf("create: inProgress=%v err=%v", inProgress, err)
		}
		var job batchv1.Job
		if err := c.Get(context.Background(), types.NamespacedName{Namespace: "ns", Name: "demo-restore-creds-3"}, &job); err != nil {
			t.Fatal(err)
		}
		env := map[string]string{}
		for _, e := range job.Spec.Template.Spec.Containers[0].Env {
			env[e.Name] = e.Value
		}
		if env["CLIENT_USER"] != "appuser" {
			t.Fatalf("CLIENT_USER=%q", env["CLIENT_USER"])
		}
		if !strings.Contains(env["EXTRA_USER_BINDINGS"], "warehouse=TT_EXTRA_USER_WAREHOUSE_CRED") {
			t.Fatalf("EXTRA_USER_BINDINGS=%q", env["EXTRA_USER_BINDINGS"])
		}
		// The script cannot guess the pod name: the operator names it, not the script.
		if env["STORAGE_POD"] != "storages-001-0" {
			t.Fatalf("STORAGE_POD=%q, want the first storage pod of the multi-CR topology", env["STORAGE_POD"])
		}
	})

	t.Run("succeeded patches annotation", func(t *testing.T) {
		h := restoreCredsHandle(5, restoreDoneAnns("fp4"))
		job := &batchv1.Job{
			ObjectMeta: metav1.ObjectMeta{
				Name: "demo-restore-creds-5", Namespace: "ns",
				Labels: map[string]string{
					"tarantool.example.org/job":  "restore-creds",
					"app.kubernetes.io/instance": "demo",
				},
			},
			Status: batchv1.JobStatus{Succeeded: 1},
		}
		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, runningStoragePod(), job).Build()
		inProgress, err := ReconcileRestoreCreds(context.Background(), c, scheme, h, "img:tt")
		if err != nil || inProgress {
			t.Fatalf("done: inProgress=%v err=%v", inProgress, err)
		}
		var updated corev1.ConfigMap
		if err := c.Get(context.Background(), types.NamespacedName{Namespace: "ns", Name: "demo"}, &updated); err != nil {
			t.Fatal(err)
		}
		if updated.Annotations[AnnotationRestoreCredsDone] != "fp4" {
			t.Fatalf("annotation=%q", updated.Annotations[AnnotationRestoreCredsDone])
		}
	})

	t.Run("cleanup stale jobs", func(t *testing.T) {
		h := restoreCredsHandle(7, restoreDoneAnns("fp6"))
		stale := &batchv1.Job{
			ObjectMeta: metav1.ObjectMeta{
				Name: "demo-restore-creds-1", Namespace: "ns",
				Labels: map[string]string{
					"tarantool.example.org/job":  "restore-creds",
					"app.kubernetes.io/instance": "demo",
				},
			},
		}
		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, runningStoragePod(), stale).Build()
		inProgress, err := ReconcileRestoreCreds(context.Background(), c, scheme, h, "img:tt")
		if err != nil || !inProgress {
			t.Fatalf("cleanup: inProgress=%v err=%v", inProgress, err)
		}
		if err := c.Get(context.Background(), types.NamespacedName{Namespace: "ns", Name: "demo-restore-creds-7"}, &batchv1.Job{}); err != nil {
			t.Fatal("current job missing")
		}
	})

	t.Run("waits for running pod", func(t *testing.T) {
		h := restoreCredsHandle(2, restoreDoneAnns("fp1"))
		pod := &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "storages-001-0", Namespace: "ns"},
			Status:     corev1.PodStatus{Phase: corev1.PodPending},
		}
		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, pod).Build()
		inProgress, err := ReconcileRestoreCreds(context.Background(), c, scheme, h, "img:tt")
		if err != nil || !inProgress {
			t.Fatalf("pending: inProgress=%v err=%v", inProgress, err)
		}
	})

	t.Run("failed job recreates", func(t *testing.T) {
		h := restoreCredsHandle(6, restoreDoneAnns("fp5"))
		job := &batchv1.Job{
			ObjectMeta: metav1.ObjectMeta{
				Name: "demo-restore-creds-6", Namespace: "ns",
				Labels: map[string]string{
					"tarantool.example.org/job":  "restore-creds",
					"app.kubernetes.io/instance": "demo",
				},
			},
			Status: batchv1.JobStatus{Failed: 1},
		}
		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, runningStoragePod(), job).Build()
		inProgress, err := ReconcileRestoreCreds(context.Background(), c, scheme, h, "img:tt")
		if err != nil || !inProgress {
			t.Fatalf("recreate: inProgress=%v err=%v", inProgress, err)
		}
	})

	t.Run("extra user password env binding", func(t *testing.T) {
		h := restoreCredsHandle(3, restoreDoneAnns("fp2"))
		h.Plat.Credentials.ExtraUsers = []sdktypes.CredentialUser{{
			Name: "reader", PasswordEnv: "READER_PASS",
		}}
		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, runningStoragePod()).Build()
		if _, err := ReconcileRestoreCreds(context.Background(), c, scheme, h, "img:tt"); err != nil {
			t.Fatal(err)
		}
		var job batchv1.Job
		if err := c.Get(context.Background(), types.NamespacedName{Namespace: "ns", Name: "demo-restore-creds-3"}, &job); err != nil {
			t.Fatal(err)
		}
		for _, e := range job.Spec.Template.Spec.Containers[0].Env {
			if e.Name == "EXTRA_USER_BINDINGS" && strings.Contains(e.Value, "reader=READER_PASS") {
				return
			}
		}
		t.Fatal("missing reader=READER_PASS binding")
	})
}

func TestReconcileRestoreCreds_RunningJobAndContextKey(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := restoreCredsHandle(8, restoreDoneAnns("fp7"))
	h.Plat.Credentials.ExtraUsers = []sdktypes.CredentialUser{
		{Name: "admin", PasswordSecretName: "skip"},
		{Name: "reader", PasswordContextKey: "reader-pass"},
		{Name: "", PasswordSecretName: "skip-empty"},
	}
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo-restore-creds-8", Namespace: "ns",
			Labels: map[string]string{
				"tarantool.example.org/job":  "restore-creds",
				"app.kubernetes.io/instance": "demo",
			},
		},
		Status: batchv1.JobStatus{Active: 1},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, runningStoragePod(), job).Build()
	inProgress, err := ReconcileRestoreCreds(context.Background(), c, scheme, h, "img:tt")
	if err != nil || !inProgress {
		t.Fatalf("running job: inProgress=%v err=%v", inProgress, err)
	}

	h2 := restoreCredsHandle(9, restoreDoneAnns("fp8"))
	h2.Plat.Credentials.ClientUser = ""
	c2 := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h2.Object, runningStoragePod()).Build()
	if _, err := ReconcileRestoreCreds(context.Background(), c2, scheme, h2, "img:tt"); err != nil {
		t.Fatal(err)
	}
	var created batchv1.Job
	if err := c2.Get(context.Background(), types.NamespacedName{Namespace: "ns", Name: "demo-restore-creds-9"}, &created); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	for _, e := range created.Spec.Template.Spec.Containers[0].Env {
		env[e.Name] = e.Value
	}
	if env["CLIENT_USER"] != "client" {
		t.Fatalf("CLIENT_USER=%q", env["CLIENT_USER"])
	}
}

func TestReconcileRestoreCreds_ExtraUserContextKeyOnly(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := restoreCredsHandle(11, restoreDoneAnns("fp10"))
	h.Plat.Credentials.ExtraUsers = []sdktypes.CredentialUser{{
		Name: "audit", PasswordContextKey: "audit-pass",
	}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, runningStoragePod()).Build()
	inProgress, err := ReconcileRestoreCreds(context.Background(), c, scheme, h, "img:tt")
	if err != nil || !inProgress {
		t.Fatalf("inProgress=%v err=%v", inProgress, err)
	}
	var job batchv1.Job
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "ns", Name: "demo-restore-creds-11"}, &job); err != nil {
		t.Fatal(err)
	}
	for _, e := range job.Spec.Template.Spec.Containers[0].Env {
		if e.Name == "EXTRA_USER_BINDINGS" && e.Value == "audit=AUDIT_PASS" {
			return
		}
	}
	t.Fatal("missing audit=AUDIT_PASS binding")
}

func TestReconcileRestoreCreds_GetPodError(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := restoreCredsHandle(13, restoreDoneAnns("fp12"))
	boom := fmt.Errorf("pod get boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).
		WithInterceptorFuncs(interceptor.Funcs{
			Get: func(ctx context.Context, cl client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if _, ok := obj.(*corev1.Pod); ok {
					return boom
				}
				return cl.Get(ctx, key, obj, opts...)
			},
		}).Build()
	_, err := ReconcileRestoreCreds(context.Background(), c, scheme, h, "img:tt")
	if !errors.Is(err, boom) {
		t.Fatalf("err=%v", err)
	}
}

func TestReconcileRestoreCreds_StaleJobCleanup(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := restoreCredsHandle(10, restoreDoneAnns("fp9"))
	stale := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name: "old-restore-creds", Namespace: "ns",
			Labels: map[string]string{
				"tarantool.example.org/job":  "restore-creds",
				"app.kubernetes.io/instance": "demo",
			},
		},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, runningStoragePod(), stale).Build()
	inProgress, err := ReconcileRestoreCreds(context.Background(), c, scheme, h, "img:tt")
	if err != nil || !inProgress {
		t.Fatalf("inProgress=%v err=%v", inProgress, err)
	}
}

func TestReconcileRestoreCreds_JobSucceeded(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	fp := "fp-done"
	h := restoreCredsHandle(15, restoreDoneAnns(fp))
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: "demo-restore-creds-15", Namespace: "ns"},
		Status:     batchv1.JobStatus{Succeeded: 1},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, runningStoragePod(), job).Build()
	inProgress, err := ReconcileRestoreCreds(context.Background(), c, scheme, h, "img:tt")
	if err != nil || inProgress {
		t.Fatalf("inProgress=%v err=%v", inProgress, err)
	}
	if h.Object.GetAnnotations()[AnnotationRestoreCredsDone] != fp {
		t.Fatalf("ann=%v", h.Object.GetAnnotations())
	}
}

func TestReconcileRestoreCreds_JobFailedRecreates(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := restoreCredsHandle(16, restoreDoneAnns("fp16"))
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: "demo-restore-creds-16", Namespace: "ns"},
		Status:     batchv1.JobStatus{Failed: 1},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, runningStoragePod(), job).Build()
	inProgress, err := ReconcileRestoreCreds(context.Background(), c, scheme, h, "img:tt")
	if err != nil || !inProgress {
		t.Fatalf("inProgress=%v err=%v", inProgress, err)
	}
}

func TestReconcileRestoreCreds_GetJobError(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := restoreCredsHandle(17, restoreDoneAnns("fp17"))
	boom := fmt.Errorf("job get boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, runningStoragePod()).
		WithInterceptorFuncs(interceptor.Funcs{
			Get: func(ctx context.Context, cl client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if _, ok := obj.(*batchv1.Job); ok {
					return boom
				}
				return cl.Get(ctx, key, obj, opts...)
			},
		}).Build()
	_, err := ReconcileRestoreCreds(context.Background(), c, scheme, h, "img:tt")
	if !errors.Is(err, boom) {
		t.Fatalf("err=%v", err)
	}
}

func TestReconcileRestoreCreds_ExtraUserPasswordEnv(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := restoreCredsHandle(18, restoreDoneAnns("fp18"))
	h.Plat.Credentials.ExtraUsers = []sdktypes.CredentialUser{{
		Name: "audit", PasswordEnv: "AUDIT_PASS",
	}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, runningStoragePod()).Build()
	inProgress, err := ReconcileRestoreCreds(context.Background(), c, scheme, h, "img:tt")
	if err != nil || !inProgress {
		t.Fatalf("inProgress=%v err=%v", inProgress, err)
	}
	var job batchv1.Job
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "ns", Name: "demo-restore-creds-18"}, &job); err != nil {
		t.Fatal(err)
	}
	for _, e := range job.Spec.Template.Spec.Containers[0].Env {
		if e.Name == "EXTRA_USER_BINDINGS" && e.Value == "audit=AUDIT_PASS" {
			return
		}
	}
	t.Fatal("missing audit=AUDIT_PASS binding")
}

func TestReconcileRestoreCreds_CleanupDeleteError(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := restoreCredsHandle(19, restoreDoneAnns("fp19"))
	stale := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name: "old-restore-creds", Namespace: "ns",
			Labels: map[string]string{
				"tarantool.example.org/job":  "restore-creds",
				"app.kubernetes.io/instance": "demo",
			},
		},
	}
	boom := fmt.Errorf("delete stale boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, runningStoragePod(), stale).
		WithInterceptorFuncs(interceptor.Funcs{
			Delete: func(ctx context.Context, cl client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
				if j, ok := obj.(*batchv1.Job); ok && j.Name == "old-restore-creds" {
					return boom
				}
				return cl.Delete(ctx, obj, opts...)
			},
		}).Build()
	_, err := ReconcileRestoreCreds(context.Background(), c, scheme, h, "img:tt")
	if !errors.Is(err, boom) {
		t.Fatalf("err=%v", err)
	}
}

func TestReconcileRestoreCreds_FailedJobDeleteError(t *testing.T) {
	t.Parallel()
	scheme := testScheme(t)
	h := restoreCredsHandle(20, restoreDoneAnns("fp20"))
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: "demo-restore-creds-20", Namespace: "ns"},
		Status:     batchv1.JobStatus{Failed: 1},
	}
	boom := fmt.Errorf("delete failed job boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, runningStoragePod(), job).
		WithInterceptorFuncs(interceptor.Funcs{
			Delete: func(ctx context.Context, cl client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
				if j, ok := obj.(*batchv1.Job); ok && j.Name == "demo-restore-creds-20" {
					return boom
				}
				return cl.Delete(ctx, obj, opts...)
			},
		}).Build()
	_, err := ReconcileRestoreCreds(context.Background(), c, scheme, h, "img:tt")
	if !errors.Is(err, boom) {
		t.Fatalf("err=%v", err)
	}
}
