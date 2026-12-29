package adapt

import (
	"context"

	"sigs.k8s.io/controller-runtime/pkg/client"

	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	sdkadapt "tarantool-operator/pkg/sdk/adapt"
	"tarantool-operator/pkg/sdk/cluster"
)

// LoadTarantoolGraph loads the multi-CR graph for a cluster name (TtCluster + product + groups).
func LoadTarantoolGraph(ctx context.Context, c client.Client, ns, clusterName string) (MultiCRInput, error) {
	out := MultiCRInput{}

	var tt ttv2alpha1.TtCluster
	if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: clusterName}, &tt); err != nil {
		return out, err
	}
	out.Cluster = &tt

	var product tarantoolv1alpha1.TarantoolCluster
	if err := sdkadapt.OptionalGet(ctx, c, ns, clusterName, &product); err != nil {
		return out, err
	}
	if product.Name != "" {
		out.Product = &product
	}

	var rsList ttv2alpha1.TtReplicasetList
	if err := c.List(ctx, &rsList, client.InNamespace(ns), client.MatchingFields{
		sdkadapt.TtClusterIndexField: clusterName,
	}); err != nil {
		return out, err
	}
	out.Replicasets = rsList.Items

	storages, err := sdkadapt.ListByClusterName(ctx, c, ns, clusterName, &tarantoolv1alpha1.TarantoolStorageList{},
		func(l *tarantoolv1alpha1.TarantoolStorageList) []tarantoolv1alpha1.TarantoolStorage { return l.Items },
		func(s *tarantoolv1alpha1.TarantoolStorage) string { return s.Spec.ClusterName },
	)
	if err != nil {
		return out, err
	}
	out.Storages = storages

	routers, err := sdkadapt.ListByClusterName(ctx, c, ns, clusterName, &tarantoolv1alpha1.TarantoolRoutersList{},
		func(l *tarantoolv1alpha1.TarantoolRoutersList) []tarantoolv1alpha1.TarantoolRouters { return l.Items },
		func(ro *tarantoolv1alpha1.TarantoolRouters) string { return ro.Spec.ClusterName },
	)
	if err != nil {
		return out, err
	}
	out.Routers = routers
	return out, nil
}

// OpsHandle builds a pipeline handle for backup/restore Jobs against a cluster graph.
func OpsHandle(ctx context.Context, c client.Client, ns, clusterName string) (*MultiCRInput, *cluster.Handle, error) {
	graph, err := LoadTarantoolGraph(ctx, c, ns, clusterName)
	if err != nil {
		return nil, nil, err
	}
	if graph.Cluster == nil {
		return &graph, nil, nil
	}
	return &graph, AggregateMultiCR(graph), nil
}
