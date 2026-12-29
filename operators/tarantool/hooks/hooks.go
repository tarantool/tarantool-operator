package hooks

import (
	sdktypes "tarantool-operator/pkg/sdk/types"
)

// TarantoolProductHooks is the TarantoolDB ProductHooks implementation.
// Application roles and app.module live in spec.config.groups (Helm values).
type TarantoolProductHooks struct {
	Config sdktypes.ConfigDesire
}

var _ sdktypes.ProductHooks = TarantoolProductHooks{}

// New returns ProductHooks for mapped config desire.
func New(cfg sdktypes.ConfigDesire) TarantoolProductHooks {
	return TarantoolProductHooks{Config: cfg}
}

// RolesCfg is empty: roles.metrics-export belongs to the Enterprise distribution
// and does not exist in the open metrics rock, so a role config for it would
// point at a module a Community Edition image does not have.
func (TarantoolProductHooks) RolesCfg() map[string]any { return nil }

func (TarantoolProductHooks) ExtraUsers() []sdktypes.CredentialUser { return nil }

func (h TarantoolProductHooks) ShardingRoles(group string) []string {
	return sdktypes.VshardShardingRoles(group)
}

func (h TarantoolProductHooks) BootstrapEnabled() bool {
	return h.Config.BootstrapEnabled
}

func (TarantoolProductHooks) ProductConfigDefaults() map[string]any { return nil }

func (TarantoolProductHooks) ConfigFingerprintExtra() string { return "" }
