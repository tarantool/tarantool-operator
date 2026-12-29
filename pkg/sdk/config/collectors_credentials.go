package config

import (
	"tarantool-operator/pkg/sdk/cluster"
	sdknaming "tarantool-operator/pkg/sdk/naming"
	"tarantool-operator/pkg/sdk/platform"
)

// CollectConfigContext returns config.context env bindings for pod Secret refs.
func CollectConfigContext(h *cluster.Handle) map[string]any {
	return map[string]any{
		yamlKeyConfig: map[string]any{
			yamlKeyContext: configContextMap(h),
		},
	}
}

// CollectCredentials returns credentials.users with config.context placeholders only.
func CollectCredentials(h *cluster.Handle) map[string]any {
	return map[string]any{
		yamlKeyCredentials: map[string]any{
			"users": credentialUsersMap(h, ttClientUser(h)),
		},
	}
}

// CollectReplicationSettings returns operator-owned replication.failover.
func CollectReplicationSettings(h *cluster.Handle) map[string]any {
	return map[string]any{yamlKeyReplication: map[string]any{
		"failover": replicationFailover(h),
	}}
}

// collectAutoExpel returns replication.autoexpel for the storages group once
// the vshard bootstrap is done. In Tarantool 3 it is a record, not a list: with
// by=prefix an instance whose name starts with the prefix is expelled from
// the replicaset after it leaves the config. Storage pods are named
// storages-NNN-R, so one prefix covers the whole group.
func collectAutoExpel(h *cluster.Handle) map[string]any {
	if h == nil || h.Object == nil {
		return nil
	}
	if a := h.Object.GetAnnotations(); a == nil || a[platform.AnnBootstrapDone] == "" {
		return nil
	}
	return map[string]any{
		"enabled":     true,
		"by":          "prefix",
		yamlKeyPrefix: sdknaming.GroupStorages + "-",
	}
}
