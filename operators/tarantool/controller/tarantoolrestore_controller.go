package controller

import (
	"context"
	"fmt"
	"strings"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/log"

	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
	tarantoolops "tarantool-operator/operators/tarantool/internal/ops"
	"tarantool-operator/pkg/sdk/backup"
	"tarantool-operator/pkg/sdk/platform"
)

// TarantoolRestoreReconciler runs one-shot restore Jobs; status lives on TarantoolRestore only.
type TarantoolRestoreReconciler struct {
	OpsReconciler
}

// +kubebuilder:rbac:groups=tarantool.example.org,resources=tarantoolrestores,verbs=get;list;watch;update;patch
// +kubebuilder:rbac:groups=tarantool.example.org,resources=tarantoolrestores/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=batch,resources=jobs,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="",resources=pods,verbs=get;list;watch;delete
// +kubebuilder:rbac:groups="",resources=persistentvolumeclaims,verbs=get;list;watch

func (r *TarantoolRestoreReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx).WithValues("tarantoolrestore", req.NamespacedName)

	var restoreCR tarantoolv1alpha1.TarantoolRestore
	if err := r.Get(ctx, req.NamespacedName, &restoreCR); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	clusterName := strings.TrimSpace(restoreCR.Spec.ClusterName)
	if clusterName == "" {
		return ctrl.Result{}, nil
	}

	h, err := r.LoadHandle(ctx, clusterName, restoreCR.Namespace)
	if err != nil {
		logger.Error(err, "load cluster handle")
		return ctrl.Result{RequeueAfter: tarantoolops.RequeueAfter}, nil
	}

	if tarantoolops.Paused(h, &restoreCR) {
		logger.Info("restore paused by annotation", "annotation", platform.AnnReconciliationLoop)
		err := tarantoolops.PatchRestoreStatus(ctx, r.Client, req.NamespacedName, func(st *tarantoolv1alpha1.TarantoolRestoreStatus) {
			st.Phase = tarantoolv1alpha1.PhaseReconcilePaused
		})
		return ctrl.Result{RequeueAfter: tarantoolops.RequeueAfter}, err
	}

	h.Ops.Restore = tarantoolops.RestoreSpecFromCR(&restoreCR)
	image := r.JobsImage(h)
	jobPrefix := fmt.Sprintf("%s-restore-%d", restoreCR.Name, restoreCR.Generation)
	opts := backup.RestoreOptions{
		Owner:              &restoreCR,
		StatusOnly:         true,
		AppliedFingerprint: restoreCR.Status.Fingerprint,
		CredsAppliedFP:     restoreCR.Status.CredsFingerprint,
		JobPrefix:          jobPrefix,
	}

	ready, waitMsg, readyErr := backup.RestoreScaffoldReady(ctx, r.Client, h)
	if readyErr != nil {
		return ctrl.Result{}, readyErr
	}
	if !ready {
		_ = tarantoolops.PatchRestoreStatus(ctx, r.Client, req.NamespacedName, func(st *tarantoolv1alpha1.TarantoolRestoreStatus) {
			st.Phase = backup.PhasePending
			st.JobName = jobPrefix
		})
		logger.Info("restore scaffold pending", "message", waitMsg)
		return tarantoolops.RequeueOnProgress(ctrl.Result{}), nil
	}

	rr, restoreErr := (&backup.RestoreManager{Client: r.Client, Scheme: r.Scheme}).ReconcileOpts(ctx, h, image, opts)
	if restoreErr != nil {
		_ = tarantoolops.PatchRestoreStatus(ctx, r.Client, req.NamespacedName, func(st *tarantoolv1alpha1.TarantoolRestoreStatus) {
			recordRestoreProgress(st, backup.PhaseFailed, rr.JobName)
		})
		return ctrl.Result{}, restoreErr
	}

	if !rr.Done {
		_ = tarantoolops.PatchRestoreStatus(ctx, r.Client, req.NamespacedName, func(st *tarantoolv1alpha1.TarantoolRestoreStatus) {
			recordRestoreProgress(st, rr.Phase, rr.JobName)
		})
		return tarantoolops.RequeueOnProgress(ctrl.Result{}), nil
	}

	fp := rr.Fingerprint
	opts.AppliedFingerprint = fp
	credsBusy, credsErr := backup.ReconcileRestoreCredsOpts(ctx, r.Client, r.Scheme, h, image, opts)
	if credsErr != nil {
		return ctrl.Result{}, credsErr
	}
	if credsBusy {
		_ = tarantoolops.PatchRestoreStatus(ctx, r.Client, req.NamespacedName, func(st *tarantoolv1alpha1.TarantoolRestoreStatus) {
			st.Phase = backup.PhaseRunning
			st.JobName = rr.JobName
			st.Fingerprint = fp
		})
		return tarantoolops.RequeueOnProgress(ctrl.Result{}), nil
	}

	_ = tarantoolops.PatchRestoreStatus(ctx, r.Client, req.NamespacedName, func(st *tarantoolv1alpha1.TarantoolRestoreStatus) {
		st.Phase = backup.PhaseSucceeded
		st.JobName = rr.JobName
		st.Fingerprint = fp
		st.CredsFingerprint = fp
	})
	return ctrl.Result{}, nil
}

// recordRestoreProgress records the phase of a restore that has not finished.
// It must not touch status.fingerprint: the next pass reads that field as the
// restore already applied, so setting it at the start made the restore report
// done before a single Job had run.
func recordRestoreProgress(st *tarantoolv1alpha1.TarantoolRestoreStatus, phase, jobName string) {
	st.Phase = phase
	st.JobName = jobName
}

func (r *TarantoolRestoreReconciler) SetupWithManager(_ context.Context, mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&tarantoolv1alpha1.TarantoolRestore{}).
		Owns(&batchv1.Job{}).
		Owns(&corev1.ConfigMap{}).
		Complete(r)
}
