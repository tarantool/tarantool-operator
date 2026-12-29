package lifecycle

import (
	"context"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"tarantool-operator/pkg/sdk/cluster"
)

// RebalanceRouterHook returns the current rebalanceRouter for save and restore in tests.
func RebalanceRouterHook() func(context.Context, *cluster.Handle, client.Client) error {
	return rebalanceRouter
}

// SetRebalanceRouterHook replaces rebalanceRouter in tests.
func SetRebalanceRouterHook(fn func(context.Context, *cluster.Handle, client.Client) error) {
	rebalanceRouter = fn
}

// ReplicationUpstreamEval returns the Lua probe used for switchover replication gates.
func ReplicationUpstreamEval() string { return replicationUpstreamEval }
