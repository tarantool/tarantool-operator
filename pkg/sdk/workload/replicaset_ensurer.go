package workload

import (
	"context"
	"fmt"
)

// ReplicasetEnsurer ensures headless Service, PVCs, and Pods for one replicaset CR.
type ReplicasetEnsurer struct {
	*Reconciler
}

// Reconcile runs per-replicaset workload ensure.
func (e *ReplicasetEnsurer) Reconcile(ctx context.Context, rw ReplicasetWorkload) error {
	if e == nil || e.Reconciler == nil {
		return fmt.Errorf("replicaset ensurer: nil reconciler")
	}
	return e.Reconciler.ReconcileReplicaset(ctx, rw)
}
