package config

import (
	sdktypes "tarantool-operator/pkg/sdk/types"
)

// GroupTopology is shard/replica counts parsed from config.groups.<name>.replicasets.
type GroupTopology struct {
	ReplicasetCount int
	ReplicaCount    int
}

// TopologyFromHierarchy derives platform topology from tier-2 config.groups.
// Returns ok=false when the group has no replicasets block.
func TopologyFromHierarchy(hier sdktypes.ConfigHierarchy) (GroupTopology, GroupTopology, bool, bool) {
	storage, storageOK := groupTopologyFromConfig(hier.Groups, "storages")
	routers, routersOK := groupTopologyFromConfig(hier.Groups, "routers")
	return storage, routers, storageOK, routersOK
}

func groupTopologyFromConfig(groups map[string]any, groupKey string) (GroupTopology, bool) {
	if len(groups) == 0 {
		return GroupTopology{}, false
	}
	raw, ok := groups[groupKey].(map[string]any)
	if !ok {
		return GroupTopology{}, false
	}
	rsMap, ok := raw["replicasets"].(map[string]any)
	if !ok || len(rsMap) == 0 {
		return GroupTopology{}, false
	}
	out := GroupTopology{ReplicasetCount: len(rsMap), ReplicaCount: 1}
	for _, rsRaw := range rsMap {
		rs, ok := rsRaw.(map[string]any)
		if !ok {
			continue
		}
		insts, ok := rs["instances"].(map[string]any)
		if !ok || len(insts) == 0 {
			continue
		}
		if n := len(insts); n > out.ReplicaCount {
			out.ReplicaCount = n
		}
	}
	return out, true
}

// TopologySpecFromHierarchy maps parsed group topology into PlatformSpec.Topology fields.
func TopologySpecFromHierarchy(hier sdktypes.ConfigHierarchy) (sdktypes.TopologySpec, bool) {
	st, rt, stOK, rtOK := TopologyFromHierarchy(hier)
	if !stOK && !rtOK {
		return sdktypes.TopologySpec{}, false
	}
	// A group that the config does not declare keeps one replicaset of one
	// instance. Declaring one group says nothing about the other.
	out := sdktypes.TopologySpec{
		StorageShards: 1, StorageReplicas: 1,
		RouterEnabled: true, RouterShards: 1, RouterReplicas: 1,
	}
	if stOK {
		out.StorageShards = st.ReplicasetCount
		if st.ReplicaCount > 0 {
			out.StorageReplicas = st.ReplicaCount
		}
	}
	if rtOK {
		out.RouterShards = rt.ReplicasetCount
		if rt.ReplicaCount > 0 {
			out.RouterReplicas = rt.ReplicaCount
		}
	}
	return out, true
}
