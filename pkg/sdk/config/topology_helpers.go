package config

import (
	"sort"

	sdktypes "tarantool-operator/pkg/sdk/types"
)

// ReplicasetNamesFromGroup returns sorted replicaset keys from config.groups.<groupKey>.
func ReplicasetNamesFromGroup(hier sdktypes.ConfigHierarchy, groupKey string) []string {
	if len(hier.Groups) == 0 {
		return nil
	}
	raw, ok := hier.Groups[groupKey].(map[string]any)
	if !ok {
		return nil
	}
	rsMap, ok := raw["replicasets"].(map[string]any)
	if !ok || len(rsMap) == 0 {
		return nil
	}
	out := make([]string, 0, len(rsMap))
	for name := range rsMap {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// FailoverModeFromHierarchy reads replication.failover from config.global overlay.
func FailoverModeFromHierarchy(hier sdktypes.ConfigHierarchy) (sdktypes.FailoverMode, bool) {
	rep, ok := hier.Global["replication"].(map[string]any)
	if !ok {
		return "", false
	}
	v, ok := rep["failover"].(string)
	if !ok || v == "" {
		return "", false
	}
	switch v {
	case failoverManual:
		return sdktypes.FailoverManual, true
	case failoverSupervised:
		return sdktypes.FailoverSupervised, true
	case "election":
		return sdktypes.FailoverElection, true
	default:
		return sdktypes.FailoverMode(v), true
	}
}
