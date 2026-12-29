package config

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
	"k8s.io/apimachinery/pkg/runtime"

	sdktypes "tarantool-operator/pkg/sdk/types"
)

// overlayDenySubstrings blocks secret material in config overlay keys (case-insensitive).
var overlayDenySubstrings = []string{"password", "secret", "token", "private_key", "private-key"}

const (
	overlayPathConfig = "config"
)

// ParseConfigHierarchy unmarshals tier-2/3 hierarchical config overrides.
func ParseConfigHierarchy(global, groups, replicasets, instances, document *runtime.RawExtension) (sdktypes.ConfigHierarchy, error) {
	var out sdktypes.ConfigHierarchy
	var err error
	if out.Global, err = parseOptionalOverlay(global, "config.global"); err != nil {
		return out, err
	}
	if out.Groups, err = parseOptionalOverlay(groups, "config.groups"); err != nil {
		return out, err
	}
	mapDeclaredTopology(out.Groups)
	if out.Replicasets, err = parseOptionalOverlay(replicasets, "config.replicasets"); err != nil {
		return out, err
	}
	if out.Instances, err = parseOptionalOverlay(instances, "config.instances"); err != nil {
		return out, err
	}
	if out.Document, err = parseOptionalOverlay(document, "config.document"); err != nil {
		return out, err
	}
	return out, nil
}

func parseOptionalOverlay(raw *runtime.RawExtension, path string) (map[string]any, error) {
	if raw == nil || len(raw.Raw) == 0 {
		return nil, nil
	}
	out, err := parseYAMLMap(raw.Raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := denySecretKeys(out, path); err != nil {
		return nil, err
	}
	if err := denyOverlayPaths(out, path); err != nil {
		return nil, err
	}
	return out, nil
}

func parseYAMLMap(raw []byte) (map[string]any, error) {
	var out map[string]any
	if err := yaml.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func denySecretKeys(m map[string]any, path string) error {
	for k, v := range m {
		p := joinOverlayPath(path, k)
		lk := strings.ToLower(k)
		for _, deny := range overlayDenySubstrings {
			if strings.Contains(lk, deny) {
				return fmt.Errorf("config overlay: key %q denied", p)
			}
		}
		if child, ok := v.(map[string]any); ok {
			if err := denySecretKeys(child, p); err != nil {
				return err
			}
		}
	}
	return nil
}

func denyOverlayPaths(m map[string]any, path string) error {
	for k, v := range m {
		p := joinOverlayPath(path, k)
		if overlayPathDenied(p) {
			return fmt.Errorf("config overlay: key %q denied (operator-owned)", p)
		}
		if child, ok := v.(map[string]any); ok {
			if err := denyOverlayPaths(child, p); err != nil {
				return err
			}
		}
	}
	return nil
}

func joinOverlayPath(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

// overlayPathDenied reports forbidden keys in user overlays (secrets + operator context).
func overlayPathDenied(p string) bool {
	parts := strings.Split(p, ".")
	for i, part := range parts {
		switch part {
		case yamlKeyCredentials:
			return true
		case yamlKeyContext:
			if i > 0 && parts[i-1] == overlayPathConfig {
				return true
			}
		}
	}
	return false
}
