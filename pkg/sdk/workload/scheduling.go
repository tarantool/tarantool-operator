package workload

import (
	corev1 "k8s.io/api/core/v1"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/placement"
)

func applyScheduling(spec *corev1.PodSpec, h *cluster.Handle, role string) {
	placement.Apply(spec, h.Plat, role)
}
