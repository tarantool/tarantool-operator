package config

import (
	"encoding/json"
	"fmt"

	"k8s.io/apimachinery/pkg/runtime"

	sdktypes "tarantool-operator/pkg/sdk/types"
)

// MergeMaps deep-merges src into dst.
func MergeMaps(dst, src map[string]any) map[string]any {
	return deepMergeMaps(dst, src)
}

func MergeHierarchy(dst *sdktypes.ConfigHierarchy, src sdktypes.ConfigHierarchy) {
	if dst == nil {
		return
	}
	dst.Global = deepMergeMaps(dst.Global, src.Global)
	dst.Groups = mergeStringKeyedMaps(dst.Groups, src.Groups)
	dst.Replicasets = mergeStringKeyedMaps(dst.Replicasets, src.Replicasets)
	dst.Instances = mergeStringKeyedMaps(dst.Instances, src.Instances)
	dst.Document = deepMergeMaps(dst.Document, src.Document)
}

func mergeStringKeyedMaps(dst, src map[string]any) map[string]any {
	if len(src) == 0 {
		return dst
	}
	if dst == nil {
		dst = map[string]any{}
	}
	for k, v := range src {
		if sm, ok := v.(map[string]any); ok {
			if dm, ok := dst[k].(map[string]any); ok {
				dst[k] = deepMergeMaps(dm, sm)
				continue
			}
		}
		dst[k] = v
	}
	return dst
}

// HierarchyFromNative parses a NativeConfig YAML fragment into global scope.
func HierarchyFromNative(raw []byte) (sdktypes.ConfigHierarchy, error) {
	if len(raw) == 0 {
		return sdktypes.ConfigHierarchy{}, nil
	}
	return ParseNativeConfigHierarchy(&runtime.RawExtension{Raw: append([]byte(nil), raw...)})
}

// ParseNativeConfigHierarchy unmarshals NativeConfig that is either flat global knobs
// or a tier-2/3 hierarchy blob ({global,groups,replicasets,instances,document}).
func ParseNativeConfigHierarchy(raw *runtime.RawExtension) (sdktypes.ConfigHierarchy, error) {
	if raw == nil || len(raw.Raw) == 0 {
		return sdktypes.ConfigHierarchy{}, nil
	}
	m, err := parseYAMLMap(raw.Raw)
	if err != nil {
		return sdktypes.ConfigHierarchy{}, fmt.Errorf("config: %w", err)
	}
	if !nativeConfigHasHierarchyRoot(m) {
		if err := denySecretKeys(m, "config"); err != nil {
			return sdktypes.ConfigHierarchy{}, err
		}
		if err := denyOverlayPaths(m, "config"); err != nil {
			return sdktypes.ConfigHierarchy{}, err
		}
		return sdktypes.ConfigHierarchy{Global: m}, nil
	}
	var global, groups, replicasets, instances, document *runtime.RawExtension
	if g, ok := m["global"].(map[string]any); ok {
		global = nativeSubMapRaw(g)
	}
	if g, ok := m["groups"].(map[string]any); ok {
		groups = nativeSubMapRaw(g)
	}
	if g, ok := m["replicasets"].(map[string]any); ok {
		replicasets = nativeSubMapRaw(g)
	}
	if g, ok := m["instances"].(map[string]any); ok {
		instances = nativeSubMapRaw(g)
	}
	if g, ok := m["document"].(map[string]any); ok {
		document = nativeSubMapRaw(g)
	}
	return ParseConfigHierarchy(global, groups, replicasets, instances, document)
}

func nativeConfigHasHierarchyRoot(m map[string]any) bool {
	for _, key := range []string{"global", yamlKeyGroups, yamlKeyReplicasets, yamlKeyInstances, "document"} {
		if _, ok := m[key]; ok {
			return true
		}
	}
	return false
}

func nativeSubMapRaw(m map[string]any) *runtime.RawExtension {
	if len(m) == 0 {
		return nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	return &runtime.RawExtension{Raw: b}
}
