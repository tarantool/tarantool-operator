package backup

import (
	"context"
	"strings"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/platform"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

func liveRestoreHandle() *cluster.Handle {
	return testHandle(func(h *cluster.Handle) {
		h.Ops.Restore = sdktypes.RestoreSpec{Enabled: true, Destination: "s3://b/p", S3SecretRef: "s3-creds"}
	})
}

func restoreFixture(t *testing.T, h *cluster.Handle, funcs interceptor.Funcs, objs ...client.Object) (*RestoreManager, client.Client) {
	t.Helper()
	scheme := testScheme(t)
	all := append([]client.Object{h.Object}, objs...)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(all...).WithInterceptorFuncs(funcs).Build()
	return &RestoreManager{Client: c, Scheme: scheme}, c
}

func gateOf(ctx context.Context, t *testing.T, c client.Client, h *cluster.Handle) string {
	t.Helper()
	var cm corev1.ConfigMap
	if err := c.Get(ctx, types.NamespacedName{Namespace: h.Namespace(), Name: h.Object.GetName()}, &cm); err != nil {
		t.Fatal(err)
	}
	return cm.Annotations[platform.AnnRestoreInProgress]
}

// The restore deletes the storage pods and its Jobs mount their volumes. The
// replicaset controller recreates a deleted pod at once, so the storage must be
// held back before the first pod is deleted, or the Jobs never get the volume.
func TestRestore_HoldsStorageBeforeDeletingPods(t *testing.T) {
	t.Parallel()
	h := liveRestoreHandle()
	var heldAtDelete string
	var c client.Client
	m, c := restoreFixture(t, h, interceptor.Funcs{
		Delete: func(ctx context.Context, cl client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
			if _, ok := obj.(*corev1.Pod); ok {
				heldAtDelete = gateOf(ctx, t, c, h)
			}
			return cl.Delete(ctx, obj, opts...)
		},
	}, runningStoragePod())

	res, err := m.ReconcileOpts(context.Background(), h, "jobs:1", RestoreOptions{StatusOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if !res.InProgress {
		t.Fatalf("result = %+v, want in progress while the pod terminates", res)
	}
	if heldAtDelete == "" {
		t.Fatal("the pod was deleted before the storage was held back")
	}
	if heldAtDelete != RestoreFingerprint(h) {
		t.Fatalf("gate = %q, want the restore fingerprint", heldAtDelete)
	}
}

func TestRestore_ReleasesStorageWhenAllMemberJobsSucceed(t *testing.T) {
	t.Parallel()
	h := liveRestoreHandle()
	m, c := restoreFixture(t, h, interceptor.Funcs{}, runningStoragePod())
	ctx := context.Background()
	opts := RestoreOptions{StatusOnly: true}

	for i := 0; i < 2; i++ { // pass 1 deletes the pod, pass 2 creates the member Jobs
		if _, err := m.ReconcileOpts(ctx, h, "jobs:1", opts); err != nil {
			t.Fatal(err)
		}
	}
	var jobs batchv1.JobList
	if err := c.List(ctx, &jobs, client.InNamespace("ns")); err != nil || len(jobs.Items) != 1 {
		t.Fatalf("member jobs = %d err=%v, want 1", len(jobs.Items), err)
	}
	if gateOf(ctx, t, c, h) == "" {
		t.Fatal("the storage must stay held while the member Jobs run")
	}

	jobs.Items[0].Status.Succeeded = 1
	if err := c.Status().Update(ctx, &jobs.Items[0]); err != nil {
		t.Fatal(err)
	}
	res, err := m.ReconcileOpts(ctx, h, "jobs:1", opts)
	if err != nil || !res.Done {
		t.Fatalf("result = %+v err=%v, want done", res, err)
	}
	if gateOf(ctx, t, c, h) != "" {
		t.Fatal("the storage was not released after the restore finished")
	}
}

func TestRestore_KeepsStorageHeldWhenAMemberJobFails(t *testing.T) {
	t.Parallel()
	h := liveRestoreHandle()
	m, c := restoreFixture(t, h, interceptor.Funcs{}, runningStoragePod())
	ctx := context.Background()
	opts := RestoreOptions{StatusOnly: true}
	for i := 0; i < 2; i++ {
		if _, err := m.ReconcileOpts(ctx, h, "jobs:1", opts); err != nil {
			t.Fatal(err)
		}
	}
	var jobs batchv1.JobList
	if err := c.List(ctx, &jobs, client.InNamespace("ns")); err != nil || len(jobs.Items) != 1 {
		t.Fatalf("member jobs = %d err=%v", len(jobs.Items), err)
	}
	jobs.Items[0].Status.Failed = 1
	if err := c.Status().Update(ctx, &jobs.Items[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ReconcileOpts(ctx, h, "jobs:1", opts); err == nil {
		t.Fatal("a failed member Job must fail the restore")
	}
	if gateOf(ctx, t, c, h) == "" {
		t.Fatal("a half-restored volume must not be handed back to a starting pod")
	}
}

// A ConfigMap has one controller owner. With a name shared by every restore of
// a cluster, the second TarantoolRestore failed with "already owned by another
// controller" and never ran.
func TestRestore_EachOwnerGetsItsOwnScriptConfigMap(t *testing.T) {
	t.Parallel()
	h := liveRestoreHandle()
	r1 := &corev1.Secret{}
	r1.SetName("r1")
	r1.SetNamespace(h.Namespace())
	r2 := &corev1.Secret{}
	r2.SetName("r2")
	r2.SetNamespace(h.Namespace())
	m, c := restoreFixture(t, h, interceptor.Funcs{}, r1, r2)
	ctx := context.Background()

	for _, owner := range []client.Object{r1, r2} {
		if err := m.ensureRestoreScript(ctx, h, RestoreOptions{Owner: owner}); err != nil {
			t.Fatalf("owner %s: %v", owner.GetName(), err)
		}
	}
	if restoreScriptCMName(h, RestoreOptions{Owner: r1}) == restoreScriptCMName(h, RestoreOptions{Owner: r2}) {
		t.Fatal("two restores share one script ConfigMap name")
	}
	var list corev1.ConfigMapList
	if err := c.List(ctx, &list, client.InNamespace(h.Namespace())); err != nil {
		t.Fatal(err)
	}
	scripts := 0
	for _, cm := range list.Items {
		if strings.HasSuffix(cm.Name, "-restore-script") {
			scripts++
		}
	}
	if scripts != 2 {
		t.Fatalf("want 2 script ConfigMaps, got %d", scripts)
	}
}

func TestBackup_EachOwnerGetsItsOwnScriptConfigMap(t *testing.T) {
	t.Parallel()
	h := testHandle(func(*cluster.Handle) {})
	b := &corev1.Secret{}
	b.SetName("b2")
	b.SetNamespace(h.Namespace())
	if scriptsConfigMapName(h, Target{Owner: b}) == scriptsConfigMapName(h, Target{}) {
		t.Fatal("a one-shot backup must not share the CronJob script ConfigMap")
	}
}
