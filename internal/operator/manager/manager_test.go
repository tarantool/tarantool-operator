package manager_test

import (
	"testing"

	"tarantool-operator/internal/operator/manager"
)

func TestSecretNamespaceCache(t *testing.T) {
	t.Parallel()
	if manager.SecretNamespaceCache("") != nil || manager.SecretNamespaceCache("  , , ") != nil {
		t.Fatal("empty should be nil")
	}
	got := manager.SecretNamespaceCache("tarantool-demo, tarantool-peer")
	if len(got) != 2 {
		t.Fatalf("len=%d %#v", len(got), got)
	}
}
