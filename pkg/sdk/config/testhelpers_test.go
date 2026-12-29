package config

import (
	"context"
	"fmt"

	"tarantool-operator/pkg/sdk/cluster"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

// collectComputed merges the operator computed collectors into one document.
func collectComputed(h *cluster.Handle, hooks sdktypes.ProductHooks) map[string]any {
	doc := deepMergeMaps(nil, CollectReplicationSettings(h))
	doc = deepMergeMaps(doc, CollectConfigContext(h))
	doc = deepMergeMaps(doc, CollectCredentials(h))
	doc = deepMergeMaps(doc, CollectGlobalIproto(h))
	doc = deepMergeMaps(doc, CollectTopology(h, hooks))
	doc = deepMergeMaps(doc, CollectIprotoInstances(h, hooks))
	return doc
}

// buildDocumentMap builds the operator-owned document before user overlays.
func buildDocumentMap(h *cluster.Handle, hooks sdktypes.ProductHooks) (map[string]any, error) {
	if hooks == nil {
		hooks = h.Hooks
	}
	doc := collectComputed(h, hooks)
	if aug, err := CollectProductAugment(h, hooks); err != nil {
		return nil, fmt.Errorf("config augment: %w", err)
	} else if len(aug) > 0 {
		doc = deepMergeMaps(doc, aug)
	}
	return doc, nil
}

func renderConfigYAMLWithHooks(ctx context.Context, h *cluster.Handle, hooks sdktypes.ProductHooks) string {
	out, err := MarshalGoconfYAML(ctx, h, hooks)
	if err != nil {
		panic("config yaml: " + err.Error())
	}
	return out
}

func renderConfigYAML(h *cluster.Handle) string {
	return renderConfigYAMLWithHooks(context.Background(), h, h.Hooks)
}
