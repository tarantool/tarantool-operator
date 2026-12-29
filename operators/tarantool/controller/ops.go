package controller

import (
	ctrl "sigs.k8s.io/controller-runtime"

	tarantoolops "tarantool-operator/operators/tarantool/internal/ops"
)

// OpsReconciler is the shared backup/restore controller base.
type OpsReconciler = tarantoolops.Reconciler

// NewOpsReconciler builds shared ops controller dependencies.
func NewOpsReconciler(mgr ctrl.Manager, jobsImage string) OpsReconciler {
	return tarantoolops.NewReconciler(mgr, jobsImage)
}
