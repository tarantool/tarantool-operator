// Package observe holds shared helpers for pod role labels.
package observe

import (
	"context"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"tarantool-operator/pkg/sdk/workload/meta"
)

// PatchVShardRoleLabel sets the vshard-role label when it differs (shared by job + runtime discover).
func PatchVShardRoleLabel(ctx context.Context, c client.Client, pod *corev1.Pod, role string) error {
	if pod == nil {
		return nil
	}
	cur := pod.DeepCopy()
	if pod.Labels == nil {
		pod.Labels = map[string]string{}
	}
	if pod.Labels[meta.LabelVShardRole] == role {
		return nil
	}
	pod.Labels[meta.LabelVShardRole] = role
	return c.Patch(ctx, pod, client.MergeFrom(cur))
}
