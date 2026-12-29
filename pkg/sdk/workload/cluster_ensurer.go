package workload

import (
	"context"
	"fmt"

	"tarantool-operator/pkg/sdk/cluster"
)

// ClusterEnsurer runs cluster-wide workloads only (see ReconcileCluster).
type ClusterEnsurer struct {
	*Reconciler
}

var _ Ensurer = (*ClusterEnsurer)(nil)

func (c *ClusterEnsurer) ReconcileAll(ctx context.Context, h *cluster.Handle) error {
	if c == nil || c.Reconciler == nil {
		return fmt.Errorf("cluster ensurer: nil reconciler")
	}
	return c.Reconciler.ReconcileCluster(ctx, h)
}

func (c *ClusterEnsurer) IsWorkloadsIncomplete() bool {
	if c == nil || c.Reconciler == nil {
		return false
	}
	return c.Reconciler.IsWorkloadsIncomplete()
}
