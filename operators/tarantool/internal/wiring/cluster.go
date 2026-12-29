package wiring

import (
	"context"

	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tarantooladapt "tarantool-operator/operators/tarantool/adapt"
	tdaddons "tarantool-operator/operators/tarantool/addons"
	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	ttcontroller "tarantool-operator/operators/tt/controller"
	sdkcluster "tarantool-operator/pkg/sdk/cluster"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

// TtCluster returns platform wiring for TDB multi-CR.
func TtCluster() ttcontroller.ClusterWiring {
	return ttcontroller.NewClusterWiring(
		ttcontroller.ClusterHandleFromGraph(tarantooladapt.LoadTarantoolGraph, func(g tarantooladapt.MultiCRInput) bool {
			return g.Product != nil
		}, tarantooladapt.AggregateMultiCR),
		ttcontroller.ClusterAddonsFromGraph(tarantooladapt.LoadTarantoolGraph, func(g tarantooladapt.MultiCRInput) bool {
			return g.Product != nil
		}, func(
			_ context.Context,
			c client.Client,
			scheme *runtime.Scheme,
			_ *ttv2alpha1.TtCluster,
			h *sdkcluster.Handle,
			jobsImage string,
			graph tarantooladapt.MultiCRInput,
		) (sdktypes.AddonReconciler, error) {
			return &tdaddons.MultiCR{
				Client:    c,
				Scheme:    scheme,
				JobsImage: jobsImage,
				Handle:    h,
				Product:   graph.Product,
			}, nil
		}),
		ttcontroller.WatchGroup(&tarantoolv1alpha1.TarantoolStorage{}, groupClusterName),
		ttcontroller.WatchGroup(&tarantoolv1alpha1.TarantoolRouters{}, groupClusterName),
		// The product CR carries the backup schedule, the spaces and the external
		// replication. It has the name of the TtCluster it belongs to.
		ttcontroller.WatchGroup(&tarantoolv1alpha1.TarantoolCluster{}, groupClusterName),
	)
}

func groupClusterName(obj client.Object) string {
	switch o := obj.(type) {
	case *tarantoolv1alpha1.TarantoolStorage:
		return o.Spec.ClusterName
	case *tarantoolv1alpha1.TarantoolRouters:
		return o.Spec.ClusterName
	case *tarantoolv1alpha1.TarantoolCluster:
		return o.Name
	default:
		return ""
	}
}
