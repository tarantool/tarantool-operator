package metrics_test

import (
	"testing"
	"time"

	"tarantool-operator/pkg/sdk/metrics"
)

func TestSetClusterPhase(t *testing.T) {
	t.Parallel()
	metrics.SetClusterPhase("ns", "demo", "Running", "tarantool")
	metrics.SetClusterPhase("ns", "demo", "Rebalancing", "tarantool")
	metrics.SetClusterPhase("ns", "demo", "", "tarantool")
}

func TestObserveHelpers(t *testing.T) {
	t.Parallel()
	metrics.ObserveReconcile("tarantool", "ready", time.Millisecond)
	metrics.ObserveOperation("", "")
	metrics.ObserveOperation("Bootstrap", "Succeeded")
	metrics.ObservePodRecreate("")
	metrics.ObservePodRecreate("trust-bundle")
	metrics.SetClusterPhase("ns", "a", "Running", "tarantool")
	metrics.SetClusterPhase("ns", "a", "Running", "tarantool") // same phase refresh
	metrics.SetClusterPhase("ns", "b", "Failed", "status")
	metrics.SetClusterPhase("ns", "a", "", "tarantool")
	metrics.SetClusterPhase("ns", "b", "", "status")
}

func TestSetClusterPhase_modeChange(t *testing.T) {
	t.Parallel()
	metrics.SetClusterPhase("ns", "mode", "Running", "tarantool")
	metrics.SetClusterPhase("ns", "mode", "Running", "status")
	metrics.SetClusterPhase("ns", "mode", "", "status")
}

func TestObserveReconcile_zeroDuration(t *testing.T) {
	t.Parallel()
	metrics.ObserveReconcile("tarantool", "error", 0)
}
