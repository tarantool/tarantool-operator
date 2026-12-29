package workload

import (
	"tarantool-operator/pkg/sdk/cluster"

	corev1 "k8s.io/api/core/v1"
)

func applyAppContainerMutator(h *cluster.Handle, c *corev1.Container, role, podName string) error {
	if h == nil || c == nil {
		return nil
	}
	m := h.MutatorOrNop()
	if err := m.MutateAppContainer(c, role, podName); err != nil {
		return err
	}
	if extra := m.ExtraEnv(role, podName); len(extra) > 0 {
		c.Env = append(c.Env, extra...)
	}
	return nil
}

func imAppBinary(c *corev1.Container) string {
	if c != nil && len(c.Command) == 1 && c.Command[0] != "" {
		return c.Command[0]
	}
	return defaultIMChild
}
