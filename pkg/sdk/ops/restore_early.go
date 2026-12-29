package ops

import (
	"context"
	"fmt"

	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"tarantool-operator/pkg/sdk/backup"
	"tarantool-operator/pkg/sdk/cluster"
)

// RestoreEarlyResult summarizes restore-before-workloads outcome.
type RestoreEarlyResult struct {
	RestorePhase   string
	RestoreMessage string
	InProgress     bool
	Blocked        bool
}

// ReconcileRestoreEarly runs scaffold + member restore Jobs (TDB cntdbRestore parity).
// When restore Jobs are running, Blocked=true and callers should requeue without workloads.
// When scaffold is not ready, returns InProgress=false so workloads can create empty cluster.
func ReconcileRestoreEarly(ctx context.Context, c client.Client, scheme *runtime.Scheme, h *cluster.Handle, jobsImage string) (RestoreEarlyResult, ctrl.Result, error) {
	var out RestoreEarlyResult
	if c == nil || h == nil {
		return out, ctrl.Result{}, fmt.Errorf("ops: client and handle required")
	}
	if !backup.RestoreNeeded(h) {
		return out, ctrl.Result{}, nil
	}
	ready, waitMsg, readyErr := backup.RestoreScaffoldReady(ctx, c, h)
	if readyErr != nil {
		return out, ctrl.Result{}, readyErr
	}
	if !ready {
		out.RestorePhase = backup.PhasePending
		out.RestoreMessage = waitMsg
		return out, ctrl.Result{}, nil
	}
	rr, restoreErr := (&backup.RestoreManager{Client: c, Scheme: scheme}).Reconcile(ctx, h, jobsImage)
	out.RestorePhase = rr.Phase
	out.RestoreMessage = rr.Message
	if restoreErr != nil {
		return out, ctrl.Result{}, restoreErr
	}
	if rr.InProgress || !rr.Done {
		out.InProgress = true
		out.Blocked = true
		return out, ctrl.Result{Requeue: true}, nil
	}
	return out, ctrl.Result{}, nil
}

// ReconcileBackup ensures backup CronJob when Ops.Backup is enabled.
func ReconcileBackup(ctx context.Context, c client.Client, scheme *runtime.Scheme, h *cluster.Handle, jobsImage string) (backup.Result, error) {
	if c == nil || h == nil {
		return backup.Result{}, fmt.Errorf("ops: client and handle required")
	}
	return (&backup.Manager{Client: c, Scheme: scheme}).Reconcile(ctx, h, jobsImage)
}
