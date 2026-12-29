package config

import (
	sdkgoconf "tarantool-operator/pkg/sdk/config/goconf"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

func hierarchyCollectorNamedMaps(hier sdktypes.ConfigHierarchy) []sdkgoconf.NamedMap {
	var out []sdkgoconf.NamedMap
	if len(hier.Global) > 0 {
		out = append(out, sdkgoconf.NamedMap{Name: "config-global", Data: hier.Global})
	}
	if len(hier.Groups) > 0 {
		out = append(out, sdkgoconf.NamedMap{Name: "config-groups", Data: map[string]any{yamlKeyGroups: hier.Groups}})
	}
	if len(hier.Replicasets) > 0 {
		out = append(out, sdkgoconf.NamedMap{Name: "config-replicasets", Data: map[string]any{yamlKeyReplicasets: hier.Replicasets}})
	}
	if len(hier.Instances) > 0 {
		out = append(out, sdkgoconf.NamedMap{Name: "config-instances", Data: map[string]any{yamlKeyInstances: hier.Instances}})
	}
	if len(hier.Document) > 0 {
		out = append(out, sdkgoconf.NamedMap{Name: "config-document", Data: hier.Document})
	}
	return out
}
