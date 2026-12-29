package workload

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"tarantool-operator/pkg/sdk/placement"
	"tarantool-operator/pkg/sdk/platform"
)

// AnnotationPodTemplateHash records the overlay and placement a pod was built from.
const AnnotationPodTemplateHash = platform.Domain + "/podTemplateHash"

// podTemplateHash digests what the operator cannot patch on a live pod: the
// replicaset overlay and the platform placement for the role. A change rolls
// the pod, like a StatefulSet template change.
func podTemplateHash(rw ReplicasetWorkload, role string) string {
	nodeSelector, tolerations, affinity := placement.ForRole(rw.Cluster.Plat, role)
	raw, err := json.Marshal(struct {
		Overlay      any `json:"overlay"`
		NodeSelector any `json:"nodeSelector"`
		Tolerations  any `json:"tolerations"`
		Affinity     any `json:"affinity"`
	}{rw.Overlay, nodeSelector, tolerations, affinity})
	if err != nil {
		// These are plain API types, so Marshal does not fail. A constant would
		// make every change invisible, so fail loudly through a distinct value.
		return "unhashable"
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}
