package config

import (
	"fmt"
	"strings"

	"tarantool-operator/pkg/sdk/cluster"
	sdknaming "tarantool-operator/pkg/sdk/naming"
	"tarantool-operator/pkg/sdk/topology"
	"tarantool-operator/pkg/sdk/tt"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload/meta"
)

// CollectGlobalIproto returns cluster-wide iproto advertise (peer/sharding) and TLS.
func CollectGlobalIproto(h *cluster.Handle) map[string]any {
	doc := map[string]any{
		yamlKeyIproto: map[string]any{
			yamlKeyAdvertise: map[string]any{
				"peer": map[string]any{
					yamlKeyLogin: tarantoolAdminUser,
				},
				yamlKeySharding: map[string]any{
					yamlKeyLogin: tarantoolAdminUser,
				},
			},
		},
	}
	if TLSEnabled(h) {
		iproto := ensureMap(doc, yamlKeyIproto)
		iproto["ssl"] = map[string]any{
			"ssl_cert": tlsCertPath,
			"ssl_key":  tlsKeyPath,
		}
	}
	return doc
}

// CollectTopology returns operator-generated groups/replicasets/instances skeleton.
// When the user declares replicasets in spec.config.groups, operator skeleton replicasets
// are omitted for that group; user overlay still merges afterward for other keys.
func CollectTopology(h *cluster.Handle, hooks sdktypes.ProductHooks) map[string]any {
	groups := map[string]any{}
	rs, rf, routerOn := topology.RouterDesired(h.Plat.Topology)
	if routerOn && !userGroupHasReplicasets(h, "routers") {
		groups["routers"] = buildTopologyGroupMap(h, hooks, sdktypes.GroupRouters, "routers", rs, rf, false)
	} else if routerOn {
		groups["routers"] = buildTopologyGroupMetadata(h, hooks, sdktypes.GroupRouters, false)
	}
	ss, sr := topology.StorageShardsRF(h.Plat.Topology)
	if !userGroupHasReplicasets(h, "storages") {
		groups["storages"] = buildTopologyGroupMap(h, hooks, sdktypes.GroupStorages, "storages", ss, sr, true)
	} else {
		groups["storages"] = buildTopologyGroupMetadata(h, hooks, sdktypes.GroupStorages, true)
	}
	return map[string]any{yamlKeyGroups: groups}
}

// CollectIprotoInstances returns per-instance iproto.listen/advertise blocks.
// User-declared replicasets still receive operator iproto; only topology skeleton is omitted.
func CollectIprotoInstances(h *cluster.Handle, _ sdktypes.ProductHooks) map[string]any {
	ssl := TLSEnabled(h)
	groups := map[string]any{}
	rs, rf, routerOn := topology.RouterDesired(h.Plat.Topology)
	if routerOn {
		if userGroupHasReplicasets(h, "routers") {
			if g := buildIprotoFromUserGroup(h, "routers", ssl); g != nil {
				groups["routers"] = g
			}
		} else {
			groups["routers"] = buildIprotoGroupMap("routers", replicasetPrefixRouter, rs, rf, ssl)
		}
	}
	ss, sr := topology.StorageShardsRF(h.Plat.Topology)
	if userGroupHasReplicasets(h, "storages") {
		if g := buildIprotoFromUserGroup(h, "storages", ssl); g != nil {
			groups["storages"] = g
		}
	} else if ss > 0 && sr > 0 {
		groups["storages"] = buildIprotoGroupMap("storages", replicasetPrefixStorage, ss, sr, ssl)
	}
	return map[string]any{yamlKeyGroups: groups}
}

func ttClientUser(h *cluster.Handle) string {
	creds := sdktypes.CredentialsRuntime{}
	if h != nil {
		creds = h.Plat.Credentials
	}
	return tt.ClientUserName(creds)
}

func buildTopologyGroupMap(
	h *cluster.Handle,
	hooks sdktypes.ProductHooks,
	group, groupKey string,
	shards, replicas int,
	storage bool,
) map[string]any {
	g := buildTopologyGroupMetadata(h, hooks, group, storage)
	replicasets := ensureMap(g, yamlKeyReplicasets)
	rsPrefix := replicasetPrefixRouter
	if storage {
		rsPrefix = replicasetPrefixStorage
	}
	for s := 0; s < shards; s++ {
		rsK8s := sdknaming.ReplicasetName(groupKey, s+1)
		insts := map[string]any{}
		for r := 0; r < replicas; r++ {
			insts[sdknaming.InstanceName(rsK8s, r)] = map[string]any{}
		}
		rsName := fmt.Sprintf("%s-%d", rsPrefix, s)
		replicasets[rsName] = map[string]any{yamlKeyInstances: insts}
	}
	return g
}

func buildTopologyGroupMetadata(h *cluster.Handle, hooks sdktypes.ProductHooks, group string, storage bool) map[string]any {
	g := map[string]any{}
	if hooks != nil {
		if rc := hooks.RolesCfg(); len(rc) > 0 {
			g["roles_cfg"] = rc
		}
		applyShardingMap(g, hooks.ShardingRoles(group))
	}
	if storage {
		repl := map[string]any{"bootstrap_strategy": bootstrapStrategy(h)}
		if autoexpel := collectAutoExpel(h); autoexpel != nil {
			repl["autoexpel"] = autoexpel
		}
		g[yamlKeyReplication] = repl
	}
	return g
}

func userGroupHasReplicasets(h *cluster.Handle, groupKey string) bool {
	if h == nil || len(h.Config.Hierarchy.Groups) == 0 {
		return false
	}
	raw, ok := h.Config.Hierarchy.Groups[groupKey].(map[string]any)
	if !ok {
		return false
	}
	rs, ok := raw[yamlKeyReplicasets].(map[string]any)
	return ok && len(rs) > 0
}

func buildIprotoGroupMap(groupKey, rsPrefix string, shards, replicas int, ssl bool) map[string]any {
	replicasets := map[string]any{}
	for s := 0; s < shards; s++ {
		rsK8s := sdknaming.ReplicasetName(groupKey, s+1)
		insts := map[string]any{}
		for r := 0; r < replicas; r++ {
			name := sdknaming.InstanceName(rsK8s, r)
			uri := fmt.Sprintf("%s.%s:%d", name, rsK8s, meta.DefaultAppPort)
			insts[name] = instanceDocMap(uri, ssl)
		}
		rsName := fmt.Sprintf("%s-%d", rsPrefix, s)
		replicasets[rsName] = map[string]any{yamlKeyInstances: insts}
	}
	return map[string]any{yamlKeyReplicasets: replicasets}
}

func buildIprotoFromUserGroup(h *cluster.Handle, groupKey string, ssl bool) map[string]any {
	if h == nil || len(h.Config.Hierarchy.Groups) == 0 {
		return nil
	}
	raw, ok := h.Config.Hierarchy.Groups[groupKey].(map[string]any)
	if !ok {
		return nil
	}
	rsMap, ok := raw[yamlKeyReplicasets].(map[string]any)
	if !ok || len(rsMap) == 0 {
		return nil
	}
	replicasets := map[string]any{}
	for rsName, rsRaw := range rsMap {
		rs, ok := rsRaw.(map[string]any)
		if !ok {
			continue
		}
		instMap, ok := rs[yamlKeyInstances].(map[string]any)
		if !ok || len(instMap) == 0 {
			continue
		}
		insts := map[string]any{}
		for instName := range instMap {
			headless := instanceHeadlessFromName(instName)
			uri := fmt.Sprintf("%s.%s:%d", instName, headless, meta.DefaultAppPort)
			insts[instName] = instanceDocMap(uri, ssl)
		}
		replicasets[rsName] = map[string]any{yamlKeyInstances: insts}
	}
	if len(replicasets) == 0 {
		return nil
	}
	return map[string]any{yamlKeyReplicasets: replicasets}
}

func instanceHeadlessFromName(instName string) string {
	if i := strings.LastIndex(instName, "-"); i > 0 {
		return instName[:i]
	}
	return instName
}
