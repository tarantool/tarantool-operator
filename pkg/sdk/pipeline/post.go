package pipeline

import (
	"context"
	"fmt"

	ctrl "sigs.k8s.io/controller-runtime"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/instance"
	"tarantool-operator/pkg/sdk/lifecycle"
	"tarantool-operator/pkg/sdk/ops"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload"
)

type postStep struct {
	InProgress bool
	Reason     string
	Message    string
	Primaries  []string
}

func reconcilePost(ctx context.Context, opt sdktypes.PipelineOptions, h *cluster.Handle, jobsImage string, ready bool) (postStep, error) {
	var step postStep
	wr := workload.ReconcilerOf(opt.Workloads)

	snap, err := instance.Discover(ctx, opt.Client, h)
	if err != nil {
		return step, fmt.Errorf("discover snapshot: %w", err)
	}
	step.Primaries = snap.Primaries

	if wr != nil {
		if step, err := reconcilePostConfigRestart(ctx, wr, h); err != nil {
			return step, err
		} else if step.InProgress {
			return step, nil
		}
	}

	if step, err := reconcilePostUpgrade(ctx, opt, h); err != nil {
		return step, err
	} else if step.InProgress {
		return step, nil
	}

	if step, err := reconcilePostRebalance(ctx, opt, h, jobsImage, ready); err != nil {
		return step, err
	} else if step.InProgress {
		return step, nil
	}

	if step, err := reconcilePostDiscover(ctx, opt, h, jobsImage, ready); err != nil {
		return step, err
	} else if step.InProgress {
		return step, nil
	}

	if opt.Scheme != nil {
		if _, err := ops.ReconcileBackup(ctx, opt.Client, opt.Scheme, h, jobsImage); err != nil {
			return step, fmt.Errorf("backup: %w", err)
		}
	}
	return step, nil
}

func reconcilePostConfigRestart(ctx context.Context, wr *workload.Reconciler, h *cluster.Handle) (postStep, error) {
	var step postStep
	cfgRes, err := wr.ReconcileConfigRestart(ctx, h)
	if err != nil {
		return step, fmt.Errorf("config restart: %w", err)
	}
	if cfgRes.InProgress {
		step.InProgress = true
		step.Reason = "ConfigRestart"
		step.Message = cfgRes.Message
	}
	return step, nil
}

func reconcilePostUpgrade(ctx context.Context, opt sdktypes.PipelineOptions, h *cluster.Handle) (postStep, error) {
	var step postStep
	if opt.DisableUpgrade {
		return step, nil
	}
	upRes, err := (&lifecycle.UpgradeManager{Client: opt.Client}).Reconcile(ctx, h)
	if err != nil {
		return step, fmt.Errorf("upgrade: %w", err)
	}
	if !upRes.Done {
		step.InProgress = true
		step.Reason = "Upgrading"
		step.Message = upRes.Message
		return step, nil
	}
	suRes, err := (&lifecycle.SchemaUpgradeManager{Client: opt.Client}).Reconcile(ctx, h, upRes.Done)
	if err != nil {
		return step, fmt.Errorf("schema upgrade: %w", err)
	}
	if suRes.InProgress {
		step.InProgress = true
		step.Reason = "SchemaUpgrade"
		step.Message = suRes.Message
	}
	return step, nil
}

func reconcilePostRebalance(ctx context.Context, opt sdktypes.PipelineOptions, h *cluster.Handle, jobsImage string, ready bool) (postStep, error) {
	var step postStep
	if opt.DisableRebalance {
		return step, nil
	}
	rbRes, err := (&lifecycle.RebalanceManager{Client: opt.Client, Scheme: opt.Scheme}).Reconcile(ctx, h, jobsImage, ready)
	if err != nil {
		return step, fmt.Errorf("rebalance: %w", err)
	}
	if rbRes.InProgress {
		step.InProgress = true
		step.Reason = "Rebalancing"
		step.Message = rbRes.Message
		return step, nil
	}
	if err := lifecycle.ApplyRebalanceState(ctx, opt.Client, h, rbRes); err != nil {
		return step, fmt.Errorf("rebalance state: %w", err)
	}
	return step, nil
}

func reconcilePostDiscover(ctx context.Context, opt sdktypes.PipelineOptions, h *cluster.Handle, jobsImage string, ready bool) (postStep, error) {
	var step postStep
	if opt.Scheme == nil {
		return step, nil
	}
	discRes, err := (&instance.DiscoverManager{Client: opt.Client, Scheme: opt.Scheme}).Reconcile(ctx, h, jobsImage, ready)
	if err != nil {
		return step, fmt.Errorf("discover: %w", err)
	}
	if discRes.InProgress {
		step.InProgress = true
		step.Reason = "DiscoveringPrimaries"
		step.Message = discRes.Message
		return step, nil
	}
	snap, err := instance.Discover(ctx, opt.Client, h)
	if err == nil {
		step.Primaries = snap.Primaries
	}
	return step, nil
}

func observeReady(ctx context.Context, opt sdktypes.PipelineOptions, h *cluster.Handle) (bool, int32, int32, error) {
	obs, err := workload.Observe(ctx, opt.Client, h)
	if err != nil {
		return false, 0, 0, err
	}
	return obs.Ready, obs.ReadyPods, obs.DesiredPods, nil
}

// reportReady is the last step of a pass that ran every phase to the end. It
// tells the sink the cluster is done, which ends the Progressing condition.
// With pods still missing it stays quiet: the workload watch requeues the pass.
func reportReady(ctx context.Context, opt sdktypes.PipelineOptions, h *cluster.Handle) error {
	if opt.Sink == nil {
		return nil
	}
	ready, readyPods, desiredPods, err := observeReady(ctx, opt, h)
	if err != nil {
		return err
	}
	if !ready {
		return nil
	}
	return opt.Sink.SetReady("cluster is configured and all pods are ready", readyPods, desiredPods)
}

func requeueAfterPost(step postStep, res ctrl.Result) ctrl.Result {
	if step.InProgress {
		return requeueResult(res)
	}
	return res
}
