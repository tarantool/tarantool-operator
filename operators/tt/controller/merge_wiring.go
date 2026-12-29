package controller

import (
	"context"
	"strings"

	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	ttadapt "tarantool-operator/operators/tt/adapt"
	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	sdkcluster "tarantool-operator/pkg/sdk/cluster"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

const (
	productTarantool    = "tarantool"
	annProductTarantool = "tarantool.example.org/product"
)

// ProductWiring is one product operator's cluster pipeline wiring.
type ProductWiring struct {
	ID     string
	Wiring ClusterWiring
}

// MergeWiring combines product wirings; unmatched TtCluster uses vanilla graph loading.
func MergeWiring(products ...ProductWiring) ClusterWiring {
	byID := map[string]ClusterWiring{}
	var watches []WatchEnqueue
	for i := range products {
		p := products[i]
		if p.ID == "" {
			continue
		}
		byID[p.ID] = p.Wiring
		watches = append(watches, p.Wiring.ExtraWatches...)
	}
	return ClusterWiring{
		BuildCluster: func(ctx context.Context, c client.Client, cluster *ttv2alpha1.TtCluster) (*sdkcluster.Handle, bool, error) {
			if w, ok := byID[productID(cluster)]; ok && w.BuildCluster != nil {
				return w.BuildCluster(ctx, c, cluster)
			}
			graph, err := ttadapt.LoadVanillaGraph(ctx, c, cluster.Namespace, cluster.Name)
			if err != nil {
				return nil, false, err
			}
			return ttadapt.AggregateVanilla(graph), false, nil
		},
		BuildAddons: func(
			ctx context.Context,
			c client.Client,
			scheme *runtime.Scheme,
			cluster *ttv2alpha1.TtCluster,
			h *sdkcluster.Handle,
			jobsImage string,
		) (sdktypes.AddonReconciler, error) {
			if w, ok := byID[productID(cluster)]; ok && w.BuildAddons != nil {
				return w.BuildAddons(ctx, c, scheme, cluster, h, jobsImage)
			}
			return nil, nil
		},
		ExtraWatches: watches,
	}
}

func productID(cluster *ttv2alpha1.TtCluster) string {
	if cluster == nil || cluster.Annotations == nil {
		return ""
	}
	a := cluster.Annotations
	for _, pair := range []struct{ key, id string }{
		{annProductTarantool, productTarantool},
	} {
		if strings.TrimSpace(a[pair.key]) == pair.id {
			return pair.id
		}
	}
	return strings.TrimSpace(a[annProductTarantool])
}
