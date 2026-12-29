package workload

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/topology"
)

// Observation is platform pod readiness for one instance.
type Observation struct {
	ReadyPods   int32
	DesiredPods int32
	Ready       bool
	Reason      string
	Message     string
}

const reasonPodsReady = "PodsReady"

// Observe lists app pods for the Handle instance and compares to desired topology.
func Observe(ctx context.Context, c client.Client, h *cluster.Handle) (Observation, error) {
	if h == nil || h.Object == nil || c == nil {
		return Observation{}, fmt.Errorf("workload.Observe: client and handle required")
	}
	if h.Labels.AppNameKey == "" || h.Labels.InstanceKey == "" {
		return Observation{}, fmt.Errorf("workload.Observe: label scheme required")
	}
	appVal := h.Labels.AppNameVal
	if appVal == "" {
		appVal = h.Labels.AppNameKey
	}
	var pods corev1.PodList
	if err := c.List(ctx, &pods,
		client.InNamespace(h.Namespace()),
		client.MatchingLabels{
			h.Labels.AppNameKey:  appVal,
			h.Labels.InstanceKey: h.Instance(),
		},
	); err != nil {
		return Observation{}, err
	}
	var readyCount int32
	for i := range pods.Items {
		if podReady(&pods.Items[i]) {
			readyCount++
		}
	}
	desired := topology.Int32Count(topology.DesiredClusterPods(h.Plat))
	if desired == 0 {
		desired = topology.Int32Count(topology.DesiredStoragePods(h.Plat.Topology))
	}
	msg := fmt.Sprintf("ready=%d/%d instance=%q", readyCount, desired, h.Instance())
	res := Observation{
		ReadyPods:   readyCount,
		DesiredPods: desired,
		Message:     msg,
		Reason:      "WaitingForPods",
	}
	if len(pods.Items) == 0 {
		res.Message = fmt.Sprintf("no pods for %s=%s", h.Labels.InstanceKey, h.Instance())
		return res, nil
	}
	if readyCount >= desired && desired > 0 {
		res.Ready = true
		res.Reason = reasonPodsReady
	}
	return res, nil
}

func podReady(p *corev1.Pod) bool {
	if p == nil || p.DeletionTimestamp != nil {
		return false
	}
	if p.Status.Phase != corev1.PodRunning {
		return false
	}
	for _, c := range p.Status.Conditions {
		if c.Type == corev1.PodReady && c.Status == corev1.ConditionTrue {
			return true
		}
	}
	return false
}
