package workload

import (
	"context"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	"tarantool-operator/pkg/sdk/metrics"
)

func deletePodForRecreate(ctx context.Context, c client.Client, pod *corev1.Pod, reason string) error {
	log.FromContext(ctx).Info("recreating pod",
		"pod", pod.Name,
		"namespace", pod.Namespace,
		"reason", reason,
	)
	metrics.ObservePodRecreate(reason)
	return c.Delete(ctx, pod)
}
