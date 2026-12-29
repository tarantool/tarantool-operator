package config

import (
	"fmt"
	"strings"

	sdktypes "tarantool-operator/pkg/sdk/types"
)

// ConditionConfigOverridden is set when user config overlaps operator-computed keys.
const ConditionConfigOverridden = "ConfigOverridden"

// DetectComputedOverrides scans user hierarchy for operator-owned key paths.
func DetectComputedOverrides(hier sdktypes.ConfigHierarchy) []string {
	var out []string
	collectOverlayOverrides(hier.Global, "config", &out)
	for g, v := range hier.Groups {
		if m, ok := v.(map[string]any); ok {
			collectOverlayOverrides(m, "config.groups."+g, &out)
		}
	}
	for rs, v := range hier.Replicasets {
		if m, ok := v.(map[string]any); ok {
			collectOverlayOverrides(m, "config.replicasets."+rs, &out)
		}
	}
	for inst, v := range hier.Instances {
		if m, ok := v.(map[string]any); ok {
			collectOverlayOverrides(m, "config.instances."+inst, &out)
		}
	}
	collectOverlayOverrides(hier.Document, "config.document", &out)
	return out
}

func collectOverlayOverrides(m map[string]any, prefix string, out *[]string) {
	if len(m) == 0 {
		return
	}
	for k, v := range m {
		p := joinOverlayPath(prefix, k)
		if overlayPathDenied(p) {
			*out = append(*out, p)
			continue
		}
		if child, ok := v.(map[string]any); ok {
			collectOverlayOverrides(child, p, out)
		}
	}
}

// OverridesMessage formats override paths for status conditions.
func OverridesMessage(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	return fmt.Sprintf("operator-owned keys ignored: %s", strings.Join(paths, ", "))
}
