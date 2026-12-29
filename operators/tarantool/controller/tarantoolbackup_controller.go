package controller

import (
	"context"
	"fmt"
	"strings"

	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/log"

	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
	tarantoolops "tarantool-operator/operators/tarantool/internal/ops"
	"tarantool-operator/pkg/sdk/backup"
	"tarantool-operator/pkg/sdk/platform"
)

// TarantoolBackupReconciler runs a one-shot box backup Job.
type TarantoolBackupReconciler struct {
	OpsReconciler
}

// +kubebuilder:rbac:groups=tarantool.example.org,resources=tarantoolbackups,verbs=get;list;watch;update;patch
// +kubebuilder:rbac:groups=tarantool.example.org,resources=tarantoolbackups/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=batch,resources=jobs,verbs=get;list;watch;create;update;patch;delete

func (r *TarantoolBackupReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx).WithValues("tarantoolbackup", req.NamespacedName)

	var cr tarantoolv1alpha1.TarantoolBackup
	if err := r.Get(ctx, req.NamespacedName, &cr); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	clusterName := strings.TrimSpace(cr.Spec.ClusterName)
	if clusterName == "" {
		return ctrl.Result{}, nil
	}
	if cr.Status.Phase == backup.PhaseSucceeded && cr.Status.JobName == backupJobName(&cr) {
		return ctrl.Result{}, nil
	}

	h, err := r.LoadHandle(ctx, clusterName, cr.Namespace)
	if err != nil {
		logger.Error(err, "load cluster handle")
		return ctrl.Result{RequeueAfter: tarantoolops.RequeueAfter}, nil
	}

	if tarantoolops.Paused(h, &cr) {
		logger.Info("backup paused by annotation", "annotation", platform.AnnReconciliationLoop)
		err := tarantoolops.PatchBackupStatus(ctx, r.Client, req.NamespacedName, func(st *tarantoolv1alpha1.TarantoolBackupStatus) {
			st.Phase = tarantoolv1alpha1.PhaseReconcilePaused
		})
		return ctrl.Result{RequeueAfter: tarantoolops.RequeueAfter}, err
	}

	h.Ops.Backup = tarantoolops.BackupSpecFromOneShot(&cr)
	image := r.JobsImage(h)
	jobName := backupJobName(&cr)

	res, err := (&backup.Manager{Client: r.Client, Scheme: r.Scheme}).ReconcileOneShot(ctx, h, image, jobName, backup.Target{Owner: &cr})
	if err != nil {
		logger.Error(err, "reconcile backup job")
		_ = tarantoolops.PatchBackupStatus(ctx, r.Client, req.NamespacedName, func(st *tarantoolv1alpha1.TarantoolBackupStatus) {
			st.Phase = backup.PhaseFailed
			st.JobName = jobName
		})
		return ctrl.Result{}, err
	}

	if err := tarantoolops.PatchBackupStatus(ctx, r.Client, req.NamespacedName, func(st *tarantoolv1alpha1.TarantoolBackupStatus) {
		st.JobName = jobName
		st.Phase = res.Phase
	}); err != nil {
		return ctrl.Result{}, err
	}
	if res.Done {
		return ctrl.Result{}, nil
	}
	return tarantoolops.RequeueOnProgress(ctrl.Result{}), nil
}

// backupJobName names the Job of this generation of the spec. A new generation
// is a new backup.
func backupJobName(cr *tarantoolv1alpha1.TarantoolBackup) string {
	name := fmt.Sprintf("%s-box-%d", cr.Name, cr.Generation)
	if len(name) > 63 {
		name = name[:63]
	}
	return name
}

func (r *TarantoolBackupReconciler) SetupWithManager(_ context.Context, mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&tarantoolv1alpha1.TarantoolBackup{}).
		Owns(&batchv1.Job{}).
		Complete(r)
}
