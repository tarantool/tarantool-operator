package workload

import (
	"context"
	"tarantool-operator/pkg/sdk/cluster"

	corev1 "k8s.io/api/core/v1"

	"tarantool-operator/pkg/sdk/recovery"
)

// RecoveryResult is an alias for the recovery-package result type.
type RecoveryResult = recovery.Result

func (r *Reconciler) recoveryRec() *recovery.Reconciler {
	return &recovery.Reconciler{Client: r.Client, Scheme: r.Scheme}
}

// ReconcilePodRecovery deletes Failed/NodeLost storage|router pods when PVC is usable.
func (r *Reconciler) ReconcilePodRecovery(ctx context.Context, h *cluster.Handle) (RecoveryResult, error) {
	return r.recoveryRec().ReconcilePodRecovery(ctx, h)
}

// ReconcilePVCReplace deletes an annotated PVC (+ owning storage pod) so ensure can recreate empty volume.
func (r *Reconciler) ReconcilePVCReplace(ctx context.Context, h *cluster.Handle) (RecoveryResult, error) {
	return r.recoveryRec().ReconcilePVCReplace(ctx, h)
}

// ListUnusablePVCs returns names of owned PVCs that are Lost or annotated unusable.
func (r *Reconciler) ListUnusablePVCs(ctx context.Context, h *cluster.Handle) ([]string, error) {
	return r.recoveryRec().ListUnusablePVCs(ctx, h)
}

func pvcUnusable(pvc *corev1.PersistentVolumeClaim) bool {
	return recovery.PVCUnusable(pvc)
}
