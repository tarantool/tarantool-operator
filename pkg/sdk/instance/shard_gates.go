package instance

import (
	corev1 "k8s.io/api/core/v1"
)

// QuorumPreservedAfterDelete reports whether enough storage pods in the shard stay Ready after ref is removed.
func QuorumPreservedAfterDelete(snap Snapshot, ref corev1.Pod, shardKey string, replicaFactor int) bool {
	if replicaFactor <= 1 {
		return true
	}
	ready := countReadyStorageInShard(snap, ref, shardKey)
	if PodReady(ref) {
		ready--
	}
	quorum := replicaFactor/2 + 1
	return ready >= quorum
}

func countReadyStorageInShard(snap Snapshot, ref corev1.Pod, shardKey string) int {
	refShard := ref.Labels[shardKey]
	n := 0
	for _, mem := range snap.ByName {
		if mem.Role != RoleStorage {
			continue
		}
		if refShard != "" && mem.Pod.Labels[shardKey] != refShard {
			continue
		}
		if PodReady(mem.Pod) {
			n++
		}
	}
	return n
}

// PodReady is true when the pod condition PodReady is True.
func PodReady(pod corev1.Pod) bool {
	for _, cond := range pod.Status.Conditions {
		if cond.Type == corev1.PodReady && cond.Status == corev1.ConditionTrue {
			return true
		}
	}
	return false
}
