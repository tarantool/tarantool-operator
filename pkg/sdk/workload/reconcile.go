package workload

import (
	"context"
	"tarantool-operator/pkg/sdk/cluster"

	"sync"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"tarantool-operator/pkg/sdk/workload/meta"
)

const (
	DefaultDataSize = "8Gi"
	DefaultImage    = "tarantool-app:latest"
	// DefaultAppFSGroup matches non-root app images (uid 1000) on local PVC.
	DefaultAppFSGroup int64 = 1000
	// DefaultShardParallelism is how many storage shards may ensure concurrently.
	DefaultShardParallelism = 4
)

// Reconciler owns Pod/PVC/Service instances without StatefulSet.
type Reconciler struct {
	Client client.Client
	Scheme *runtime.Scheme
	// DefaultInstanceManagerImage is the image with /tarantool-im (operator image in product installs).
	DefaultInstanceManagerImage string
	// MaxPodDeletesPerReconcile caps Spec-driven pod recreates per ReconcileAll (default 1).
	// Scale-up creates are unlimited. Zero means DefaultMaxPodDeletesPerReconcile.
	MaxPodDeletesPerReconcile int
	// ShardParallelism caps concurrent storage-shard ensure workers (default 4; 1 = serial).
	ShardParallelism int

	// WorkloadsIncomplete is set when a recreate was deferred by the delete budget.
	WorkloadsIncomplete bool
	podDeletes          int
	mutateMu            sync.Mutex
}

// ClusterInstance resolves the stable instance label value for a CR.
func ClusterInstance(h *cluster.Handle) string {
	return h.Instance()
}

func baseLabels(instance, role string) map[string]string {
	return meta.BaseLabels(instance, role)
}

// platformLabelsForRole returns optional track labels (e.g. tarantool.example.org/*) from the CR.
func platformLabelsForRole(h *cluster.Handle, role string) map[string]string {
	if h == nil {
		return nil
	}
	switch role {
	case RoleStorage:
		return h.Plat.Storage.TemplateLabels
	case RoleRouter:
		return h.Plat.Router.TemplateLabels
	}
	return nil
}

// podLabels is baseLabels plus optional track labels from the CR.
// Operator-owned keys always win over chart extras.
func podLabels(h *cluster.Handle, instance, role string) map[string]string {
	out := map[string]string{}
	for k, v := range platformLabelsForRole(h, role) {
		out[k] = v
	}
	for k, v := range baseLabels(instance, role) {
		out[k] = v
	}
	return out
}

// syncPodLabels patches missing/changed labels onto an existing pod (no recreate).
func (r *Reconciler) syncPodLabels(ctx context.Context, pod *corev1.Pod, want map[string]string) error {
	needPatch := false
	for k, v := range want {
		if pod.Labels[k] != v {
			needPatch = true
			break
		}
	}
	if !needPatch {
		return nil
	}
	base := pod.DeepCopy()
	if pod.Labels == nil {
		pod.Labels = map[string]string{}
	}
	for k, v := range want {
		pod.Labels[k] = v
	}
	return r.Client.Patch(ctx, pod, client.MergeFrom(base))
}
