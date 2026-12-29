package types_test

import (
	"testing"

	corev1 "k8s.io/api/core/v1"

	sdktypes "tarantool-operator/pkg/sdk/types"
)

func TestNopMutator(t *testing.T) {
	t.Parallel()
	m := sdktypes.NopMutator{}
	c := &corev1.Container{Name: "app"}
	if err := m.MutateAppContainer(c, sdktypes.RoleStorage, "p"); err != nil {
		t.Fatal(err)
	}
	vols, mounts, sides, err := m.ExtraPodSpec(sdktypes.RoleStorage, "p")
	if err != nil || vols != nil || mounts != nil || sides != nil {
		t.Fatal(err)
	}
	if env := m.ExtraEnv(sdktypes.RoleRouter, "p"); env != nil {
		t.Fatal(env)
	}
}
