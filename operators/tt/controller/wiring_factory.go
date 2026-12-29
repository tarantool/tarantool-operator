package controller

import (
	"context"

	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	sdkcluster "tarantool-operator/pkg/sdk/cluster"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload"
	"tarantool-operator/pkg/sdk/workload/meta"
)

// NewClusterWiring builds ClusterWiring from product callbacks.
func NewClusterWiring(
	buildCluster func(context.Context, client.Client, *ttv2alpha1.TtCluster) (*sdkcluster.Handle, bool, error),
	buildAddons func(context.Context, client.Client, *runtime.Scheme, *ttv2alpha1.TtCluster, *sdkcluster.Handle, string) (sdktypes.AddonReconciler, error),
	watches ...WatchEnqueue,
) ClusterWiring {
	return ClusterWiring{
		BuildCluster: buildCluster,
		BuildAddons:  buildAddons,
		ExtraWatches: watches,
	}
}

// ClusterHandleFromGraph loads a product graph and maps it into a Handle.
func ClusterHandleFromGraph[G any](
	load func(context.Context, client.Client, string, string) (G, error),
	hasProduct func(G) bool,
	aggregate func(G) *sdkcluster.Handle,
) func(context.Context, client.Client, *ttv2alpha1.TtCluster) (*sdkcluster.Handle, bool, error) {
	return func(ctx context.Context, c client.Client, cluster *ttv2alpha1.TtCluster) (*sdkcluster.Handle, bool, error) {
		graph, err := load(ctx, c, cluster.Namespace, cluster.Name)
		if err != nil {
			return nil, false, err
		}
		if !hasProduct(graph) {
			return nil, true, nil
		}
		return aggregate(graph), false, nil
	}
}

// ClusterAddonsFromGraph builds product addons from a loaded graph.
func ClusterAddonsFromGraph[G any](
	load func(context.Context, client.Client, string, string) (G, error),
	hasProduct func(G) bool,
	build func(context.Context, client.Client, *runtime.Scheme, *ttv2alpha1.TtCluster, *sdkcluster.Handle, string, G) (sdktypes.AddonReconciler, error),
) func(context.Context, client.Client, *runtime.Scheme, *ttv2alpha1.TtCluster, *sdkcluster.Handle, string) (sdktypes.AddonReconciler, error) {
	return func(
		ctx context.Context,
		c client.Client,
		scheme *runtime.Scheme,
		cluster *ttv2alpha1.TtCluster,
		h *sdkcluster.Handle,
		jobsImage string,
	) (sdktypes.AddonReconciler, error) {
		graph, err := load(ctx, c, cluster.Namespace, cluster.Name)
		if err != nil || !hasProduct(graph) {
			return nil, err
		}
		return build(ctx, c, scheme, cluster, h, jobsImage, graph)
	}
}

// MapGroupToCluster enqueues TtCluster from a product group CR spec.clusterName.
func MapGroupToCluster(clusterName func(client.Object) string) handler.MapFunc {
	return func(_ context.Context, obj client.Object) []reconcile.Request {
		if obj == nil {
			return nil
		}
		return MapClusterRef(clusterName(obj), obj.GetNamespace())
	}
}

// WatchGroup wires a product group CR to TtCluster reconcile.
func WatchGroup(obj client.Object, clusterName func(client.Object) string) WatchEnqueue {
	return WatchEnqueue{
		Object:  obj,
		MapFunc: MapGroupToCluster(clusterName),
	}
}

// StorageRouterReplicasetHooks builds a Handle for storage/router TtReplicaset workloads.
type StorageRouterReplicasetHooks[P any, S any, R any] struct {
	OptionalProduct func(*P) *P
	LoadProduct     func(ctx context.Context, c client.Client, rs *ttv2alpha1.TtReplicaset, dst *P) error
	LoadStorage     func(ctx context.Context, c client.Client, rs *ttv2alpha1.TtReplicaset, dst *S) error
	LoadRouters     func(ctx context.Context, c client.Client, rs *ttv2alpha1.TtReplicaset, dst *R) error
	StoragePersist  func(*S) workload.ReplicasetPersistence
	Aggregate       func(clusterCR *ttv2alpha1.TtCluster, product *P, storages []*S, routers []*R, rs *ttv2alpha1.TtReplicaset) *sdkcluster.Handle
}

// BuildStorageRouterReplicaset returns ReplicasetWiring for storage and router groups.
func BuildStorageRouterReplicaset[P any, S any, R any](hooks StorageRouterReplicasetHooks[P, S, R]) ReplicasetWiring {
	return ReplicasetWiring{
		Build: func(
			ctx context.Context,
			c client.Client,
			clusterCR *ttv2alpha1.TtCluster,
			rs *ttv2alpha1.TtReplicaset,
		) (*sdkcluster.Handle, string, workload.ReplicasetPersistence, error) {
			var product P
			_ = hooks.LoadProduct(ctx, c, rs, &product)

			role := RoleForGroup(rs.Spec.Group)
			var storages []*S
			var routers []*R
			persist := workload.ReplicasetPersistence{}

			if role == meta.RoleStorage {
				var storage S
				if err := hooks.LoadStorage(ctx, c, rs, &storage); err == nil {
					storages = []*S{&storage}
					if hooks.StoragePersist != nil {
						persist = hooks.StoragePersist(&storage)
					}
				}
			} else {
				var routersCR R
				if err := hooks.LoadRouters(ctx, c, rs, &routersCR); err == nil {
					routers = []*R{&routersCR}
				}
			}

			if rs.Spec.PodTemplate != nil {
				persist = ApplyReplicasetPodTemplate(rs, persist)
			}

			h := hooks.Aggregate(clusterCR, hooks.OptionalProduct(&product), storages, routers, rs)
			return h, role, persist, nil
		},
	}
}
