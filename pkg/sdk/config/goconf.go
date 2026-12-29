package config

import (
	"context"

	"tarantool-operator/pkg/sdk/cluster"
	sdkgoconf "tarantool-operator/pkg/sdk/config/goconf"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

func configCollectors(h *cluster.Handle, hooks sdktypes.ProductHooks) ([]sdkgoconf.NamedMap, error) {
	if hooks == nil && h != nil {
		hooks = h.Hooks
	}
	out, err := baseConfigCollectors(h, hooks)
	if err != nil {
		return nil, err
	}
	out = appendHierarchyCollectors(out, h)
	// User config-groups overlay follows topology; iproto must win over empty/null instance stubs.
	out = append(out, sdkgoconf.NamedMap{Name: "iproto-instances", Data: CollectIprotoInstances(h, hooks)})
	return out, nil
}

func baseConfigCollectors(h *cluster.Handle, hooks sdktypes.ProductHooks) ([]sdkgoconf.NamedMap, error) {
	out := append([]sdkgoconf.NamedMap{},
		sdkgoconf.NamedMap{Name: "defaults", Data: DefaultGlobalKnobs()},
		sdkgoconf.NamedMap{Name: collectorReplication, Data: CollectReplicationSettings(h)},
		sdkgoconf.NamedMap{Name: collectorConfigContext, Data: CollectConfigContext(h)},
		sdkgoconf.NamedMap{Name: yamlKeyCredentials, Data: CollectCredentials(h)},
		sdkgoconf.NamedMap{Name: "iproto-global", Data: CollectGlobalIproto(h)},
		sdkgoconf.NamedMap{Name: "topology", Data: CollectTopology(h, hooks)},
	)
	if aug, err := CollectProductAugment(h, hooks); err != nil {
		return nil, err
	} else if len(aug) > 0 {
		out = append(out, sdkgoconf.NamedMap{Name: "product-augment", Data: aug})
	}
	if product := CollectProductDefaults(hooks); len(product) > 0 {
		out = append(out, sdkgoconf.NamedMap{Name: "product-defaults", Data: product})
	}
	return out, nil
}

func appendHierarchyCollectors(out []sdkgoconf.NamedMap, h *cluster.Handle) []sdkgoconf.NamedMap {
	return append(out, hierarchyCollectorNamedMaps(h.Config.Hierarchy)...)
}

// MarshalGoconfYAML renders config.yml via go-config.
func MarshalGoconfYAML(ctx context.Context, h *cluster.Handle, hooks sdktypes.ProductHooks) (string, error) {
	src, err := configCollectors(h, hooks)
	if err != nil {
		return "", err
	}
	return sdkgoconf.MarshalYAMLFromMaps(ctx, src, true)
}

// ValidateGoconfYAML validates config against Tarantool JSON Schema.
func ValidateGoconfYAML(ctx context.Context, h *cluster.Handle, hooks sdktypes.ProductHooks) error {
	src, err := configCollectors(h, hooks)
	if err != nil {
		return err
	}
	if err := ValidateCredentialCollectors(src); err != nil {
		return err
	}
	if err := sdkgoconf.ValidateFromMaps(ctx, src); err != nil {
		return WrapValidationError(err)
	}
	return nil
}
