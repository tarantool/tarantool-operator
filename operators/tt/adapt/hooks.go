package adapt

import sdktypes "tarantool-operator/pkg/sdk/types"

// VanillaHooks is a no-op ProductHooks for plain TtCluster.
type VanillaHooks struct{}

var _ sdktypes.ProductHooks = VanillaHooks{}

func (VanillaHooks) RolesCfg() map[string]any              { return nil }
func (VanillaHooks) ExtraUsers() []sdktypes.CredentialUser { return nil }
func (VanillaHooks) ShardingRoles(string) []string         { return nil }
func (VanillaHooks) BootstrapEnabled() bool                { return false }
func (VanillaHooks) ProductConfigDefaults() map[string]any { return nil }
func (VanillaHooks) ConfigFingerprintExtra() string        { return "" }
