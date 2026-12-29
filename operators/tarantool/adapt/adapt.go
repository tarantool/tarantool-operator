// Package adapt maps multi-CR TDB graph into SDK PlatformSpec / Handle / hooks.
package adapt

import (
	"tarantool-operator/operators/tarantool/hooks"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload/meta"
)

// Hooks returns ProductHooks for mapped config desire.
func Hooks(cfg sdktypes.ConfigDesire) sdktypes.ProductHooks {
	return hooks.New(cfg)
}

// LabelScheme returns the TDB label scheme.
func LabelScheme() sdktypes.LabelScheme {
	return meta.DefaultLabelScheme()
}
