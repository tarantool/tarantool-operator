package lifecycle

import (
	"context"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/platform"
)

const (
	// AnnotationTopologyApplied stores the last applied topology fingerprint (rebalance gate).
	AnnotationTopologyApplied = platform.AnnTopologyApplied
	// AnnotationRebalancePhase tracks rebalance state machine when CR status lacks fields.
	AnnotationRebalancePhase = platform.AnnRebalancePhase
)

const (
	RebalancePhaseIdle           = "Idle"
	RebalancePhasePending        = "Pending"
	RebalancePhaseRunning        = "Running"
	RebalancePhaseWaitingHealthy = "WaitingHealthy"
	RebalancePhaseApplied        = "Applied"
)

func annotationGet(obj client.Object, key string) string {
	if obj == nil {
		return ""
	}
	if a := obj.GetAnnotations(); a != nil {
		return a[key]
	}
	return ""
}

func patchAnnotation(ctx context.Context, c client.Client, obj client.Object, key, value string) error {
	return cluster.PatchAnnotation(ctx, c, obj, key, value)
}
