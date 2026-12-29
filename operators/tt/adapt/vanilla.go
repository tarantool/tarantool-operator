package adapt

import (
	"context"
	"strings"

	"sigs.k8s.io/controller-runtime/pkg/client"

	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	sdkadapt "tarantool-operator/pkg/sdk/adapt"
	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/config"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload/meta"
)

const ttClusterIndexName = sdkadapt.TtClusterIndexField

// VanillaInput is a standalone TtCluster graph (no product CR).
type VanillaInput struct {
	Cluster     *ttv2alpha1.TtCluster
	Replicasets []ttv2alpha1.TtReplicaset
}

// LoadVanillaGraph loads TtCluster and its TtReplicasets.
func LoadVanillaGraph(ctx context.Context, c client.Client, ns, clusterName string) (VanillaInput, error) {
	out := VanillaInput{}
	var ttCluster ttv2alpha1.TtCluster
	if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: clusterName}, &ttCluster); err != nil {
		return out, err
	}
	out.Cluster = &ttCluster
	var rsList ttv2alpha1.TtReplicasetList
	if err := c.List(ctx, &rsList, client.InNamespace(ns), client.MatchingFields{
		ttClusterIndexName: clusterName,
	}); err != nil {
		return out, err
	}
	out.Replicasets = rsList.Items
	return out, nil
}

// AggregateVanilla maps a vanilla graph into an SDK Handle.
func AggregateVanilla(in VanillaInput) *cluster.Handle {
	if in.Cluster == nil {
		return nil
	}
	return newVanillaHandle(in)
}

func newVanillaHandle(in VanillaInput) *cluster.Handle {
	cfg := configDesireFromVanilla(in)
	plat := platformSpecFromVanilla(in)
	return &cluster.Handle{
		Object:    in.Cluster,
		Plat:      plat,
		Config:    cfg,
		Ops:       sdktypes.OpsDesire{},
		Hooks:     VanillaHooks{},
		Labels:    meta.DefaultLabelScheme(),
		Mutator:   sdktypes.NopMutator{},
		Augmenter: sdktypes.NopAugmenter{},
	}
}

func configDesireFromVanilla(in VanillaInput) sdktypes.ConfigDesire {
	cfg := sdktypes.ConfigDesire{
		Failover:          sdktypes.FailoverElection,
		BootstrapStrategy: "auto",
		BootstrapEnabled:  false,
	}
	sdkadapt.MergeClusterHierarchy(&cfg, sdkadapt.ClusterHierarchyInput{
		Config: in.Cluster.Spec.Config,
	})
	sdkadapt.MergeReplicasetHierarchy(&cfg, replicasetHierarchyInputs(in.Replicasets))
	if mode, ok := config.FailoverModeFromHierarchy(cfg.Hierarchy); ok {
		cfg.Failover = mode
	}
	cfg.Publish = publishTargetFromVanilla(in.Cluster)
	return cfg
}

func platformSpecFromVanilla(in VanillaInput) sdktypes.PlatformSpec {
	topo := sdktypes.TopologySpec{StorageReplicas: 1, RouterReplicas: 1}
	if in.Cluster != nil && in.Cluster.Spec.Config != nil {
		hier, err := config.ParseNativeConfigHierarchy(config.NativeConfigRaw(in.Cluster.Spec.Config))
		if err == nil {
			if t, ok := config.TopologySpecFromHierarchy(hier); ok {
				topo = t
			}
		}
	}
	plat := sdktypes.PlatformSpec{
		Topology:      topo,
		RouterEnabled: topo.RouterShards > 0,
	}
	if in.Cluster != nil {
		if sec := strings.TrimSpace(in.Cluster.Spec.CredentialsSecret); sec != "" {
			plat.Credentials.ClientSecretName = sec
		}
		if in.Cluster.Annotations != nil {
			sdktypes.ApplyLifecycleAnnotations(&plat, in.Cluster.Annotations)
		}
	}
	return plat
}

func publishTargetFromVanilla(ttCluster *ttv2alpha1.TtCluster) sdktypes.PublishTarget {
	out := sdktypes.PublishTarget{Mode: "file"}
	if ttCluster == nil {
		return out
	}
	out.FileSecretName = ttCluster.Name + "-config"
	if t := strings.TrimSpace(ttCluster.Spec.ConfigDelivery.Type); t != "" {
		out.Mode = t
	}
	return out
}

func replicasetHierarchyInputs(rs []ttv2alpha1.TtReplicaset) []sdkadapt.ReplicasetHierarchyInput {
	out := make([]sdkadapt.ReplicasetHierarchyInput, len(rs))
	for i := range rs {
		out[i] = sdkadapt.ReplicasetHierarchyInput{
			Name:            rs[i].Name,
			Config:          rs[i].Spec.Config,
			InstanceConfigs: rs[i].Spec.InstanceConfigs,
		}
	}
	return out
}
