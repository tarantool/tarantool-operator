package config

import (
	"tarantool-operator/pkg/sdk/cluster"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

// CollectProductDefaults returns product-wide knobs (credential roles, iproto/console, …).
func CollectProductDefaults(hooks sdktypes.ProductHooks) map[string]any {
	if hooks == nil {
		return nil
	}
	return hooks.ProductConfigDefaults()
}

// groupsSkeleton merges topology and per-instance iproto fragments (operator groups subtree).
func groupsSkeleton(h *cluster.Handle, hooks sdktypes.ProductHooks) map[string]any {
	doc := deepMergeMaps(nil, CollectTopology(h, hooks))
	return deepMergeMaps(doc, CollectIprotoInstances(h, hooks))
}

// CollectProductAugment applies ConfigAugmenter (e.g. TDB extrepl peers) on the groups skeleton.
func CollectProductAugment(h *cluster.Handle, hooks sdktypes.ProductHooks) (map[string]any, error) {
	if h == nil || h.Augmenter == nil {
		return nil, nil
	}
	doc := groupsSkeleton(h, hooks)
	if TLSEnabled(h) {
		doc = deepMergeMaps(doc, CollectGlobalIproto(h))
	}
	if err := applyAugmenter(h, doc); err != nil {
		return nil, err
	}
	groups, _ := doc[yamlKeyGroups].(map[string]any)
	if len(groups) == 0 {
		return nil, nil
	}
	return map[string]any{yamlKeyGroups: groups}, nil
}
