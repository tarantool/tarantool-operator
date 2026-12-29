package workload

import (
	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/workload/meta"
)

// DesignatedRoleLabel returns the vshard role label for a storage replica index.
func DesignatedRoleLabel(replicaIdx int) string {
	if replicaIdx == 0 {
		return meta.VShardRolePrimary
	}
	return meta.VShardRoleReplica
}

func labelsMatch(have, want map[string]string) bool {
	for k, v := range want {
		if have[k] != v {
			return false
		}
	}
	return true
}

// AllowStorageScaleDown reports whether surplus storage pods may be deleted.
func AllowStorageScaleDown(h *cluster.Handle) bool {
	if h.Plat.ScaleDownPolicy == meta.ScaleDownPolicyForce {
		return true
	}
	if h.Object.GetAnnotations() != nil && h.Object.GetAnnotations()[meta.AnnotationAllowScaleDown] == "true" {
		return true
	}
	return false
}
