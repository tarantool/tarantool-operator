package instance

import (
	"context"

	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"tarantool-operator/pkg/sdk/cluster"
)

// DiscoverManager probes box.info.ro via iproto and patches vshard-role labels.
type DiscoverManager struct {
	Client client.Client
	Scheme *runtime.Scheme
}

type DiscoverResult struct {
	InProgress bool
	Message    string
}

// Reconcile ensures primary discovery after cluster is Ready (at most once per generation).
func (m *DiscoverManager) Reconcile(ctx context.Context, h *cluster.Handle, _ string, ready bool) (DiscoverResult, error) {
	return m.reconcileRuntimeDiscover(ctx, h, ready)
}

func patchAnnotation(ctx context.Context, c client.Client, obj client.Object, key, value string) error {
	return cluster.PatchAnnotation(ctx, c, obj, key, value)
}
