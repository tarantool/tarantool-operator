package hooks

import (
	"testing"

	sdktypes "tarantool-operator/pkg/sdk/types"
)

func TestTDBProductHooks(t *testing.T) {
	h := New(sdktypes.ConfigDesire{BootstrapEnabled: true})
	if !h.BootstrapEnabled() {
		t.Fatal("bootstrap enabled")
	}
	if h.ShardingRoles(sdktypes.GroupStorages) == nil {
		t.Fatal("sharding roles")
	}
	if h.RolesCfg() != nil {
		t.Fatalf("roles_cfg must not name a role the Community Edition lacks: %v", h.RolesCfg())
	}
}
