package workload

import (
	"context"
	"fmt"

	"tarantool-operator/pkg/sdk/cluster"
)

// ReconcileCluster ensures cluster-wide workloads (credentials, config, services, PDBs).
// Per-replicaset Pod/PVC ensure uses ReplicasetEnsurer / ReconcileReplicaset (multi-CR).
func (r *Reconciler) ReconcileCluster(ctx context.Context, h *cluster.Handle) error {
	r.BeginWorkloadsPass()
	if err := r.ReconcileCredentials(ctx, h); err != nil {
		return fmt.Errorf("credentials: %w", err)
	}
	if err := r.ReconcileClusterConfig(ctx, h); err != nil {
		return fmt.Errorf("configmap: %w", err)
	}
	if err := r.ReconcileManagedServices(ctx, h); err != nil {
		return fmt.Errorf("managed services: %w", err)
	}
	if err := r.ReconcilePDBs(ctx, h); err != nil {
		return fmt.Errorf("pdb: %w", err)
	}
	return nil
}
