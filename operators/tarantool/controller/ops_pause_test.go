package controller

import (
	"context"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	sdkadapt "tarantool-operator/pkg/sdk/adapt"
	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
	"tarantool-operator/pkg/sdk/platform"
)

func opsPauseClient(t *testing.T, objs ...client.Object) client.Client {
	t.Helper()
	return fake.NewClientBuilder().WithScheme(deleteTestScheme(t)).
		WithStatusSubresource(&tarantoolv1alpha1.TarantoolBackup{}, &tarantoolv1alpha1.TarantoolRestore{}).
		WithIndex(&ttv2alpha1.TtReplicaset{}, sdkadapt.TtClusterIndexField, func(o client.Object) []string {
			rs, _ := o.(*ttv2alpha1.TtReplicaset)
			if rs == nil {
				return nil
			}
			return []string{rs.Spec.ClusterName}
		}).
		WithObjects(objs...).Build()
}

func opsTt(paused bool) *ttv2alpha1.TtCluster {
	tt := &ttv2alpha1.TtCluster{ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: testNS}}
	if paused {
		tt.Annotations = map[string]string{platform.AnnReconciliationLoop: platform.ReconciliationDisabled}
	}
	return tt
}

func opsReq(name string) ctrl.Request {
	return ctrl.Request{NamespacedName: types.NamespacedName{Namespace: testNS, Name: name}}
}

func noJobs(t *testing.T, c client.Client) {
	t.Helper()
	var jobs batchv1.JobList
	if err := c.List(context.Background(), &jobs, client.InNamespace(testNS)); err != nil {
		t.Fatal(err)
	}
	if len(jobs.Items) != 0 {
		t.Fatalf("jobs = %d while the cluster is paused, want 0", len(jobs.Items))
	}
}

func TestTarantoolBackup_PausedClusterCreatesNoJob(t *testing.T) {
	t.Parallel()
	cr := &tarantoolv1alpha1.TarantoolBackup{
		ObjectMeta: metav1.ObjectMeta{Name: "b1", Namespace: testNS},
		Spec:       tarantoolv1alpha1.TarantoolBackupSpec{ClusterRef: commonv1.ClusterRef{ClusterName: "demo"}, Destination: "s3://x", S3SecretRef: "s3"},
	}
	c := opsPauseClient(t, opsTt(true), cr)
	r := &TarantoolBackupReconciler{OpsReconciler: OpsReconciler{Client: c, Scheme: c.Scheme()}}
	res, err := r.Reconcile(context.Background(), opsReq("b1"))
	if err != nil {
		t.Fatal(err)
	}
	if res.RequeueAfter == 0 {
		t.Fatal("a paused backup must requeue so it resumes without an edit")
	}
	noJobs(t, c)
	var got tarantoolv1alpha1.TarantoolBackup
	if err := c.Get(context.Background(), opsReq("b1").NamespacedName, &got); err != nil {
		t.Fatal(err)
	}
	if got.Status.Phase != tarantoolv1alpha1.PhaseReconcilePaused {
		t.Fatalf("phase = %q, want %q", got.Status.Phase, tarantoolv1alpha1.PhaseReconcilePaused)
	}
}

func TestTarantoolBackup_PausedItselfCreatesNoJob(t *testing.T) {
	t.Parallel()
	cr := &tarantoolv1alpha1.TarantoolBackup{
		ObjectMeta: metav1.ObjectMeta{
			Name: "b1", Namespace: testNS,
			Annotations: map[string]string{platform.AnnReconciliationLoop: platform.ReconciliationDisabled},
		},
		Spec: tarantoolv1alpha1.TarantoolBackupSpec{ClusterRef: commonv1.ClusterRef{ClusterName: "demo"}, Destination: "s3://x", S3SecretRef: "s3"},
	}
	c := opsPauseClient(t, opsTt(false), cr)
	r := &TarantoolBackupReconciler{OpsReconciler: OpsReconciler{Client: c, Scheme: c.Scheme()}}
	if _, err := r.Reconcile(context.Background(), opsReq("b1")); err != nil {
		t.Fatal(err)
	}
	noJobs(t, c)
}

func TestTarantoolRestore_PausedClusterCreatesNoJobOrPodDelete(t *testing.T) {
	t.Parallel()
	cr := &tarantoolv1alpha1.TarantoolRestore{
		ObjectMeta: metav1.ObjectMeta{Name: "r1", Namespace: testNS},
		Spec:       tarantoolv1alpha1.TarantoolRestoreSpec{ClusterRef: commonv1.ClusterRef{ClusterName: "demo"}, Destination: "s3://x", S3SecretRef: "s3"},
	}
	c := opsPauseClient(t, opsTt(true), cr)
	r := &TarantoolRestoreReconciler{OpsReconciler: OpsReconciler{Client: c, Scheme: c.Scheme()}}
	res, err := r.Reconcile(context.Background(), opsReq("r1"))
	if err != nil {
		t.Fatal(err)
	}
	if res.RequeueAfter == 0 {
		t.Fatal("a paused restore must requeue")
	}
	noJobs(t, c)
	var got tarantoolv1alpha1.TarantoolRestore
	if err := c.Get(context.Background(), opsReq("r1").NamespacedName, &got); err != nil {
		t.Fatal(err)
	}
	if got.Status.Phase != tarantoolv1alpha1.PhaseReconcilePaused {
		t.Fatalf("phase = %q", got.Status.Phase)
	}
}

// The next pass reads status.fingerprint as the restore already applied. A
// restore that is still running, or has failed, must leave it empty.
func TestRecordRestoreProgress_LeavesTheAppliedFingerprintAlone(t *testing.T) {
	t.Parallel()
	for _, phase := range []string{"Pending", "Running", "Failed"} {
		st := tarantoolv1alpha1.TarantoolRestoreStatus{}
		recordRestoreProgress(&st, phase, "r1-restore-1")
		if st.Fingerprint != "" {
			t.Fatalf("%s: fingerprint = %q, want empty until the restore is done", phase, st.Fingerprint)
		}
		if st.Phase != phase || st.JobName != "r1-restore-1" {
			t.Fatalf("%s: status = %+v", phase, st)
		}
	}
}

// A finished Job is garbage collected after its TTL. The next reconcile, for
// instance after an operator restart, found no Job and ran the backup again.
// The status says the backup of this generation is done, so nothing runs.
func TestTarantoolBackup_SucceededBackupDoesNotRunAgain(t *testing.T) {
	t.Parallel()
	cr := &tarantoolv1alpha1.TarantoolBackup{
		ObjectMeta: metav1.ObjectMeta{Name: "b1", Namespace: testNS, Generation: 1},
		Spec:       tarantoolv1alpha1.TarantoolBackupSpec{ClusterRef: commonv1.ClusterRef{ClusterName: "demo"}, Destination: "s3://x", S3SecretRef: "s3"},
		Status:     tarantoolv1alpha1.TarantoolBackupStatus{Phase: "Succeeded", JobName: "b1-box-1"},
	}
	c := opsPauseClient(t, opsTt(false), cr)
	r := &TarantoolBackupReconciler{OpsReconciler: OpsReconciler{Client: c, Scheme: c.Scheme(), DefaultJobsImage: "jobs:1"}}
	if _, err := r.Reconcile(context.Background(), opsReq("b1")); err != nil {
		t.Fatal(err)
	}
	noJobs(t, c)

	// Editing the spec bumps the generation: that is a new backup.
	var cur tarantoolv1alpha1.TarantoolBackup
	if err := c.Get(context.Background(), opsReq("b1").NamespacedName, &cur); err != nil {
		t.Fatal(err)
	}
	cur.Generation = 2
	if err := c.Update(context.Background(), &cur); err != nil {
		t.Fatal(err)
	}
	if got := backupJobName(&cur); got == "b1-box-1" {
		t.Fatalf("job name %q does not change with the generation", got)
	}
}
