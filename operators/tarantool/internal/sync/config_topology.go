package sync

import (
	"context"

	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
	sdkconfig "tarantool-operator/pkg/sdk/config"
)

// ProductGroupsFromConfig patches TarantoolStorage/TarantoolRouters replica counts from spec.config.groups.
func ProductGroupsFromConfig(ctx context.Context, c client.Client, tdb *tarantoolv1alpha1.TarantoolCluster) error {
	return sdkconfig.SyncProductGroupsFromConfig(tdb.Spec.Config,
		func(replicasets, replicas int32) error {
			key := types.NamespacedName{Namespace: tdb.Namespace, Name: "storages"}
			return sdkconfig.PatchStorageGroupTopology(ctx, c, key, tdb.Name, replicasets, replicas, &tarantoolv1alpha1.TarantoolStorage{}, func(s *tarantoolv1alpha1.TarantoolStorage) (string, int32, int32, func(int32, int32)) {
				return s.Spec.ClusterName, s.Spec.Replicasets, s.Spec.Replicas, func(rs, r int32) {
					s.Spec.Replicasets, s.Spec.Replicas = rs, r
				}
			})
		},
		func(replicas int32) error {
			key := types.NamespacedName{Namespace: tdb.Namespace, Name: "routers"}
			return sdkconfig.PatchRouterGroupTopology(ctx, c, key, tdb.Name, replicas, &tarantoolv1alpha1.TarantoolRouters{}, func(ro *tarantoolv1alpha1.TarantoolRouters) (string, int32, func(int32)) {
				return ro.Spec.ClusterName, ro.Spec.Replicas, func(r int32) { ro.Spec.Replicas = r }
			})
		},
	)
}
