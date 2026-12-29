package adapt

import (
	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
	"tarantool-operator/pkg/sdk/config"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

// ClusterHierarchyInput carries cluster-level native config (global + groups scopes).
type ClusterHierarchyInput struct {
	Config *commonv1.NativeConfig
}

// ReplicasetHierarchyInput carries replicaset-level native config and per-instance overlays.
type ReplicasetHierarchyInput struct {
	Name            string
	Config          *commonv1.NativeConfig
	InstanceConfigs map[string]commonv1.NativeConfig
}

// MergeClusterHierarchy merges native config and per-group overlays into cfg.Hierarchy.
func MergeClusterHierarchy(cfg *sdktypes.ConfigDesire, in ClusterHierarchyInput) {
	if cfg == nil {
		return
	}
	if in.Config != nil {
		hier, _ := config.ParseNativeConfigHierarchy(config.NativeConfigRaw(in.Config))
		cfg.Hierarchy = hier
	}
}

// MergeProductNativeConfig merges a product-level native config fragment.
func MergeProductNativeConfig(cfg *sdktypes.ConfigDesire, native *commonv1.NativeConfig) {
	if cfg == nil || native == nil {
		return
	}
	frag, _ := config.ParseNativeConfigHierarchy(config.NativeConfigRaw(native))
	config.MergeHierarchy(&cfg.Hierarchy, frag)
	if mode, ok := config.FailoverModeFromHierarchy(cfg.Hierarchy); ok {
		cfg.Failover = mode
	}
}

// MergeGroupNativeConfig merges one group CR native config into hierarchy.groups[name].
func MergeGroupNativeConfig(cfg *sdktypes.ConfigDesire, name string, native *commonv1.NativeConfig) {
	if cfg == nil || native == nil {
		return
	}
	hier, _ := config.ParseNativeConfigHierarchy(config.NativeConfigRaw(native))
	if cfg.Hierarchy.Groups == nil {
		cfg.Hierarchy.Groups = map[string]any{}
	}
	cfg.Hierarchy.Groups[name] = hier.Global
}

// MergeReplicasetHierarchy merges replicaset native and per-instance overlays.
func MergeReplicasetHierarchy(cfg *sdktypes.ConfigDesire, replicasets []ReplicasetHierarchyInput) {
	if cfg == nil {
		return
	}
	for i := range replicasets {
		rs := replicasets[i]
		if rs.Config != nil {
			frag, _ := config.ParseNativeConfigHierarchy(config.NativeConfigRaw(rs.Config))
			if cfg.Hierarchy.Replicasets == nil {
				cfg.Hierarchy.Replicasets = map[string]any{}
			}
			cfg.Hierarchy.Replicasets[rs.Name] = frag.Global
		}
		for inst, ic := range rs.InstanceConfigs {
			frag, err := config.HierarchyFromNative(ic.RawExtension.Raw)
			if err != nil || len(frag.Global) == 0 {
				continue
			}
			if cfg.Hierarchy.Instances == nil {
				cfg.Hierarchy.Instances = map[string]any{}
			}
			key := rs.Name + "/" + inst
			if existing, ok := cfg.Hierarchy.Instances[key].(map[string]any); ok {
				cfg.Hierarchy.Instances[key] = config.MergeMaps(existing, frag.Global)
			} else {
				cfg.Hierarchy.Instances[key] = frag.Global
			}
		}
	}
}
