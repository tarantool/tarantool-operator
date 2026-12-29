package pipeline

import (
	"context"
	"fmt"

	ctrl "sigs.k8s.io/controller-runtime"

	"tarantool-operator/pkg/sdk/backup"
	"tarantool-operator/pkg/sdk/cluster"
	sdkconfig "tarantool-operator/pkg/sdk/config"
	"tarantool-operator/pkg/sdk/failure"
	"tarantool-operator/pkg/sdk/ops"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload"
)

func (r *Reconciler) prepareOptions(h *cluster.Handle) (sdktypes.PipelineOptions, error) {
	if r == nil {
		return sdktypes.PipelineOptions{}, fmt.Errorf("pipeline: nil reconciler")
	}
	if h == nil || h.Object == nil {
		return sdktypes.PipelineOptions{}, fmt.Errorf("pipeline: Handle required")
	}
	opt := r.Options
	if opt.Client == nil {
		return sdktypes.PipelineOptions{}, fmt.Errorf("pipeline: Client required")
	}
	if opt.Hooks == nil {
		if h.Hooks == nil {
			return sdktypes.PipelineOptions{}, fmt.Errorf("pipeline: ProductHooks required")
		}
		opt.Hooks = h.Hooks
	}
	if opt.Sink == nil {
		return sdktypes.PipelineOptions{}, fmt.Errorf("pipeline: StatusSink required")
	}
	if opt.Mutator == nil {
		opt.Mutator = h.MutatorOrNop()
	}
	if h.Hooks == nil {
		h.Hooks = opt.Hooks
	}
	if h.Mutator == nil {
		h.Mutator = opt.Mutator
	}
	if h.Augmenter == nil {
		h.Augmenter = opt.Augmenter
	}
	if h.Labels.AppNameKey == "" {
		h.Labels = opt.Labels
	}
	return opt, nil
}

func reconcileRestoreEarlyPhase(ctx context.Context, opt sdktypes.PipelineOptions, h *cluster.Handle, img string) (ctrl.Result, bool, error) {
	if opt.Scheme == nil {
		return ctrl.Result{}, false, nil
	}
	restoreRes, restoreCtrl, restoreErr := ops.ReconcileRestoreEarly(ctx, opt.Client, opt.Scheme, h, img)
	if restoreErr != nil {
		_ = opt.Sink.SetFailed(failure.ReasonRestoreError, restoreErr.Error())
		return ctrl.Result{}, true, restoreErr
	}
	if restoreRes.Blocked {
		msg := restoreRes.RestoreMessage
		if msg == "" {
			msg = "restore in progress"
		}
		_ = opt.Sink.SetProgressing("Restoring", msg, 0, 0)
		return restoreCtrl, true, nil
	}
	if restoreRes.RestorePhase == backup.PhaseSucceeded {
		msg := restoreRes.RestoreMessage
		if msg == "" {
			msg = "restore succeeded"
		}
		_ = opt.Sink.SetProgressing("RestoreSucceeded", msg, 0, 0)
	} else if restoreRes.RestoreMessage != "" && backup.RestoreNeeded(h) {
		_ = opt.Sink.SetProgressing("Restoring", restoreRes.RestoreMessage, 0, 0)
	}
	return ctrl.Result{}, false, nil
}

func reconcileWorkloadsPhase(ctx context.Context, opt sdktypes.PipelineOptions, h *cluster.Handle) (*workload.Reconciler, ctrl.Result, bool, error) {
	if opt.Workloads == nil {
		return nil, ctrl.Result{}, false, nil
	}
	ens, ok := opt.Workloads.(workload.Ensurer)
	if !ok {
		return nil, ctrl.Result{}, false, fmt.Errorf("pipeline: Workloads must implement workload.Ensurer")
	}
	wr := workload.ReconcilerOf(opt.Workloads)
	if wr != nil {
		if step, err := reconcileRecoveryGates(ctx, wr, h); err != nil {
			_ = opt.Sink.SetFailed(failure.ReasonRecoveryFailed, err.Error())
			return wr, ctrl.Result{}, true, err
		} else if step.InProgress {
			setProgressingSink(opt, step.Reason, step.Message)
			return wr, requeueResult(ctrl.Result{}), true, nil
		}
	}
	if err := ens.ReconcileAll(ctx, h); err != nil {
		_ = opt.Sink.SetFailed(failure.ReasonWorkloadFailed, err.Error())
		return wr, ctrl.Result{}, true, err
	}
	if ens.IsWorkloadsIncomplete() {
		_ = opt.Sink.SetProgressing("WorkloadsIncomplete", "pod recreate deferred by budget", 0, 0)
		return wr, ctrl.Result{Requeue: true}, true, nil
	}
	return wr, ctrl.Result{}, false, nil
}

func reconcileConfigPostPhase(ctx context.Context, opt sdktypes.PipelineOptions, h *cluster.Handle, img string, wr *workload.Reconciler) (ctrl.Result, bool, error) {
	if wr == nil {
		return ctrl.Result{}, false, nil
	}
	cfgStep, cfgErr := reconcileConfig(ctx, opt, h, img)
	if cfgErr != nil {
		reason := failure.ReasonConfigError
		if sdkconfig.IsInvalidConfig(cfgErr) {
			reason = failure.ReasonInvalidConfig
		} else if backup.RestoreNeeded(h) {
			reason = failure.ReasonRestoreError
		}
		setFailedSink(opt, reason, cfgErr.Error())
		return ctrl.Result{}, true, cfgErr
	}
	if cfgStep.InProgress {
		setProgressingSink(opt, cfgStep.Reason, cfgStep.Message)
		return requeueResult(ctrl.Result{}), true, nil
	}

	ready, readyPods, desiredPods, obsErr := observeReady(ctx, opt, h)
	if obsErr != nil {
		return ctrl.Result{}, true, obsErr
	}
	postStep, postErr := reconcilePost(ctx, opt, h, img, ready)
	if postErr != nil {
		setFailedSink(opt, failure.ReasonPostConfig, postErr.Error())
		return ctrl.Result{}, true, postErr
	}
	if postStep.InProgress {
		_ = opt.Sink.SetProgressing(postStep.Reason, postStep.Message, readyPods, desiredPods)
		return requeueAfterPost(postStep, ctrl.Result{}), true, nil
	}
	return ctrl.Result{}, false, nil
}

func reconcileAddonsPhase(ctx context.Context, opt sdktypes.PipelineOptions, h *cluster.Handle) (ctrl.Result, bool, error) {
	if opt.Addons == nil {
		return ctrl.Result{}, false, nil
	}
	res, err := opt.Addons.ReconcileAddons(ctx, h.Object, h.Plat)
	if err != nil {
		_ = opt.Sink.SetFailed(failure.ReasonAddonFailed, err.Error())
		return res, true, err
	}
	if res.Requeue || res.RequeueAfter > 0 {
		return res, true, nil
	}
	return ctrl.Result{}, false, nil
}
