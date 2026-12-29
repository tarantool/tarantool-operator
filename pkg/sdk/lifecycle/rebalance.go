package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"tarantool-operator/pkg/sdk/cluster"
	sdkconfig "tarantool-operator/pkg/sdk/config"
	"tarantool-operator/pkg/sdk/vshard"
	"tarantool-operator/pkg/sdk/workload"
)

// RebalanceResult describes vshard topology transition progress.
type RebalanceResult struct {
	Needed      bool
	InProgress  bool
	Fingerprint string
	Phase       string
	Message     string
	ApplyFP     bool
}

// RebalanceManager drives topology transitions via iproto on the router.
type RebalanceManager struct {
	Client client.Client
	Scheme *runtime.Scheme
}

// rebalanceRouter runs vshard rebalance on the cluster router (overridable in tests).
var rebalanceRouter = func(ctx context.Context, h *cluster.Handle, c client.Client) error {
	cli, err := sdkconfig.ConnectClusterRouter(ctx, c, h)
	if err != nil {
		return err
	}
	defer func() { _ = cli.Close() }()
	return vshard.Rebalance(ctx, cli)
}

// Reconcile runs when bootstrap/vshard is enabled and topology fingerprint changes.
func (m *RebalanceManager) Reconcile(ctx context.Context, h *cluster.Handle, _ string, ready bool) (RebalanceResult, error) {
	res := RebalanceResult{}
	if m == nil || m.Client == nil || h == nil {
		return res, fmt.Errorf("rebalance: manager and handle required")
	}
	if h.Hooks != nil && !h.Hooks.BootstrapEnabled() {
		res.Phase = RebalancePhaseIdle
		res.Message = "rebalance skipped (bootstrap disabled)"
		return res, nil
	}

	fp := workload.TopologyFingerprint(h)
	res.Fingerprint = fp
	applied := annotationGet(h.Object, AnnotationTopologyApplied)
	phase := annotationGet(h.Object, AnnotationRebalancePhase)

	if applied == "" {
		res.Phase = RebalancePhaseIdle
		res.Message = "initial topology; rebalance not required"
		res.ApplyFP = true
		return res, nil
	}
	if applied == fp && phase != RebalancePhaseWaitingHealthy {
		res.Phase = RebalancePhaseIdle
		res.Message = "topology unchanged"
		return res, nil
	}

	res.Needed = true
	if phase == RebalancePhaseWaitingHealthy {
		return rebalanceAfterComplete(ready, fp, &res), nil
	}

	err := rebalanceRouter(ctx, h, m.Client)
	if err != nil {
		if isRebalanceRetryable(err) {
			res.InProgress = true
			res.Phase = RebalancePhaseRunning
			res.Message = "vshard rebalance in progress (router not ready)"
			return res, nil
		}
		return res, fmt.Errorf("vshard rebalance: %w", err)
	}
	return rebalanceAfterComplete(ready, fp, &res), nil
}

func rebalanceAfterComplete(ready bool, fp string, res *RebalanceResult) RebalanceResult {
	if !ready {
		res.InProgress = true
		res.Phase = RebalancePhaseWaitingHealthy
		res.Message = "vshard rebalance done; waiting for pods healthy"
		return *res
	}
	res.Needed = false
	res.InProgress = false
	res.Phase = RebalancePhaseApplied
	res.ApplyFP = true
	res.Fingerprint = fp
	res.Message = "rebalance applied; topology fingerprint updated"
	return *res
}

// ApplyRebalanceState patches topology/rebalance annotations after a successful pass.
func ApplyRebalanceState(ctx context.Context, c client.Client, h *cluster.Handle, rb RebalanceResult) error {
	if c == nil || h == nil || !rb.ApplyFP {
		return nil
	}
	if rb.Fingerprint != "" {
		if err := patchAnnotation(ctx, c, h.Object, AnnotationTopologyApplied, rb.Fingerprint); err != nil {
			return err
		}
	}
	phase := rb.Phase
	if phase == "" {
		phase = RebalancePhaseIdle
	}
	return patchAnnotation(ctx, c, h.Object, AnnotationRebalancePhase, phase)
}

func isRebalanceRetryable(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, sub := range []string{
		"connect", "connection refused", "no such host", "i/o timeout",
		"router not ready", "router status", "not connected", "not active",
	} {
		if strings.Contains(msg, sub) {
			return true
		}
	}
	return false
}
