// Package workload materializes storage/router Pod+PVC+Service without StatefulSet.
package workload

import (
	"context"

	"tarantool-operator/pkg/sdk/cluster"
)

// Ensurer is the platform workload surface ClusterPipeline calls.
type Ensurer interface {
	ReconcileAll(ctx context.Context, h *cluster.Handle) error
	IsWorkloadsIncomplete() bool
}
