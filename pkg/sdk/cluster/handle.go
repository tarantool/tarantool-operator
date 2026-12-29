// Package cluster is the SDK runtime handle for one product CR without Kind imports.
package cluster

import (
	"sigs.k8s.io/controller-runtime/pkg/client"

	sdknaming "tarantool-operator/pkg/sdk/naming"
	"tarantool-operator/pkg/sdk/platform"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

// Handle is what platform Ensure*/config/ops code operates on.
//
// Layers:
//   - Plat   — core PlatformSpec (workloads/network/recovery)
//   - Config — ConfigDesire (config.yml / publish / bootstrap)
//   - Ops    — OpsDesire (backup/restore); zero = off
//   - Product — opaque product extensions; SDK never type-asserts it
//
// Products build Handle in adapt (CR → Plat/Config/Ops + Hooks + Product).
type Handle struct {
	Object    client.Object
	Plat      sdktypes.PlatformSpec
	Config    sdktypes.ConfigDesire
	Ops       sdktypes.OpsDesire
	Hooks     sdktypes.ProductHooks
	Labels    sdktypes.LabelScheme
	Mutator   sdktypes.PodMutator
	Augmenter sdktypes.ConfigAugmenter
	// Product is product-private state (for example per-product queue or command metadata).
	// Only the owning operator may type-assert it.
	Product any
}

func (h *Handle) Name() string {
	if h == nil || h.Object == nil {
		return ""
	}
	return h.Object.GetName()
}

func (h *Handle) Namespace() string {
	if h == nil || h.Object == nil {
		return ""
	}
	return h.Object.GetNamespace()
}

func (h *Handle) Instance() string {
	if h == nil || h.Object == nil {
		return ""
	}
	partOfKey := platform.AnnPartOf
	return sdknaming.ClusterInstance(h.Object, h.Labels.InstanceKey, partOfKey)
}

func (h *Handle) MutatorOrNop() sdktypes.PodMutator {
	if h == nil || h.Mutator == nil {
		return sdktypes.NopMutator{}
	}
	return h.Mutator
}
