package wiring

import (
	"context"

	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tarantooladapt "tarantool-operator/operators/tarantool/adapt"
	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	ttcontroller "tarantool-operator/operators/tt/controller"
	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/workload"
)

// TtReplicaset returns platform wiring for TDB TtReplicaset workloads.
func TtReplicaset() ttcontroller.ReplicasetWiring {
	return ttcontroller.BuildStorageRouterReplicaset(ttcontroller.StorageRouterReplicasetHooks[
		tarantoolv1alpha1.TarantoolCluster,
		tarantoolv1alpha1.TarantoolStorage,
		tarantoolv1alpha1.TarantoolRouters,
	]{
		OptionalProduct: optionalProduct,
		LoadProduct: func(ctx context.Context, c client.Client, rs *ttv2alpha1.TtReplicaset, dst *tarantoolv1alpha1.TarantoolCluster) error {
			return c.Get(ctx, types.NamespacedName{Namespace: rs.Namespace, Name: rs.Spec.ClusterName}, dst)
		},
		LoadStorage: func(ctx context.Context, c client.Client, rs *ttv2alpha1.TtReplicaset, dst *tarantoolv1alpha1.TarantoolStorage) error {
			return c.Get(ctx, types.NamespacedName{Namespace: rs.Namespace, Name: rs.Spec.Group}, dst)
		},
		LoadRouters: func(ctx context.Context, c client.Client, rs *ttv2alpha1.TtReplicaset, dst *tarantoolv1alpha1.TarantoolRouters) error {
			return c.Get(ctx, types.NamespacedName{Namespace: rs.Namespace, Name: rs.Spec.Group}, dst)
		},
		StoragePersist: groupPersistence,
		Aggregate: func(clusterCR *ttv2alpha1.TtCluster, product *tarantoolv1alpha1.TarantoolCluster, storages []*tarantoolv1alpha1.TarantoolStorage, routers []*tarantoolv1alpha1.TarantoolRouters, rs *ttv2alpha1.TtReplicaset) *cluster.Handle {
			return tarantooladapt.AggregateMultiCR(tarantooladapt.MultiCRInput{
				Cluster:     clusterCR,
				Product:     product,
				Storages:    storages,
				Routers:     routers,
				Replicasets: []ttv2alpha1.TtReplicaset{*rs},
			})
		},
	})
}

func optionalProduct(p *tarantoolv1alpha1.TarantoolCluster) *tarantoolv1alpha1.TarantoolCluster {
	if p == nil || p.Name == "" {
		return nil
	}
	return p
}

func groupPersistence(s *tarantoolv1alpha1.TarantoolStorage) workload.ReplicasetPersistence {
	if s == nil {
		return workload.ReplicasetPersistence{}
	}
	return ttcontroller.GroupPersistenceFromCommon(s.Spec.Persistence, s.Spec.PodTemplate)
}
