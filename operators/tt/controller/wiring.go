package controller

import (
	"context"
	"strings"

	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	sdkcluster "tarantool-operator/pkg/sdk/cluster"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload"
)

// TTClusterIndexName is the field index on TtReplicaset.spec.clusterName.
const TTClusterIndexName = ttClusterIndexName

// WatchEnqueue wires a secondary object to TtCluster reconcile.
type WatchEnqueue struct {
	Object  client.Object
	MapFunc handler.MapFunc
}

// ClusterWiring loads product graph into a Handle and optional pipeline addons.
type ClusterWiring struct {
	BuildCluster func(ctx context.Context, c client.Client, cluster *ttv2alpha1.TtCluster) (*sdkcluster.Handle, bool, error)
	BuildAddons  func(ctx context.Context, c client.Client, scheme *runtime.Scheme, cluster *ttv2alpha1.TtCluster, h *sdkcluster.Handle, jobsImage string) (sdktypes.AddonReconciler, error)
	ExtraWatches []WatchEnqueue
}

// ReplicasetWiring builds workload context for one TtReplicaset.
type ReplicasetWiring struct {
	Build func(ctx context.Context, c client.Client, cluster *ttv2alpha1.TtCluster, rs *ttv2alpha1.TtReplicaset) (*sdkcluster.Handle, string, workload.ReplicasetPersistence, error)
}

// ManagedProduct limits reconciliation to clusters of this product (tarantool).
// The Tarantool operator also manages clusters with no product annotation.

func clusterManagedBy(cluster *ttv2alpha1.TtCluster, managedProduct string) bool {
	if managedProduct == "" {
		return true
	}
	pid := productID(cluster)
	switch managedProduct {
	case productTarantool:
		return pid == "" || pid == productTarantool
	default:
		return pid == managedProduct
	}
}

// MapClusterRef enqueues TtCluster by spec.clusterName reference.
func MapClusterRef(clusterName, ns string) []reconcile.Request {
	return mapClusterRefToCluster(clusterName, ns)
}

func mapClusterRefToCluster(clusterName, ns string) []reconcile.Request {
	if strings.TrimSpace(clusterName) == "" {
		return nil
	}
	return []reconcile.Request{{NamespacedName: types.NamespacedName{
		Namespace: ns,
		Name:      clusterName,
	}}}
}
