package workload

import (
	corev1 "k8s.io/api/core/v1"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/tt"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

// applyElectionPreStop adds a best-effort demote hook before SIGTERM when replication.failover=election.
func applyElectionPreStop(pod *corev1.Pod, h *cluster.Handle, role string) {
	if pod == nil || h == nil || role != RoleStorage {
		return
	}
	mode := h.Config.Failover
	if mode != "" && mode != sdktypes.FailoverElection {
		return
	}
	script := tt.ElectionPreStopScript()
	for i := range pod.Spec.Containers {
		c := &pod.Spec.Containers[i]
		if c.Name != containerNameTarantool {
			continue
		}
		c.Lifecycle = &corev1.Lifecycle{
			PreStop: &corev1.LifecycleHandler{
				Exec: &corev1.ExecAction{
					Command: tt.ShellInlineCommand(script),
				},
			},
		}
		return
	}
}
