package config

import (
	"tarantool-operator/pkg/sdk/cluster"
)

func applyAugmenter(h *cluster.Handle, doc map[string]any) error {
	if h == nil || h.Augmenter == nil || doc == nil {
		return nil
	}
	return h.Augmenter.AugmentConfig(doc)
}
