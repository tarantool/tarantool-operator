package pipeline

import (
	"context"
	"fmt"
	"strings"

	ctrl "sigs.k8s.io/controller-runtime"

	"tarantool-operator/pkg/sdk/backup"
	"tarantool-operator/pkg/sdk/cluster"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload"
)

const reasonRecovery = "Recovery"

type configStep struct {
	InProgress bool
	Reason     string
	Message    string
}

func reconcileConfig(ctx context.Context, opt sdktypes.PipelineOptions, h *cluster.Handle, jobsImage string) (configStep, error) {
	var step configStep
	wr := workload.ReconcilerOf(opt.Workloads)
	if wr == nil {
		return step, nil
	}
	if backup.RestoreNeeded(h) {
		step.InProgress = true
		step.Reason = "Restoring"
		step.Message = "deferring publish/bootstrap until restore completes"
		return step, nil
	}

	if err := wr.ReconcileConfigPublish(ctx, h, jobsImage); err != nil {
		return step, fmt.Errorf("config publish: %w", err)
	}

	credsInProgress, err := backup.ReconcileRestoreCreds(ctx, opt.Client, opt.Scheme, h, jobsImage)
	if err != nil {
		return step, fmt.Errorf("restore-creds: %w", err)
	}
	if credsInProgress {
		step.InProgress = true
		step.Reason = "RestoreCreds"
		step.Message = "applying cluster credentials after restore"
		return step, nil
	}

	if h.Hooks != nil && h.Hooks.BootstrapEnabled() {
		bootInProgress, bootErr := wr.ReconcileBootstrap(ctx, h, jobsImage)
		if bootErr != nil {
			return step, fmt.Errorf("bootstrap: %w", bootErr)
		}
		if bootInProgress {
			step.InProgress = true
			step.Reason = "Bootstrapping"
			step.Message = "vshard bootstrap in progress"
			return step, nil
		}
	}
	return step, nil
}

func reconcileRecoveryGates(ctx context.Context, wr *workload.Reconciler, h *cluster.Handle) (configStep, error) {
	var step configStep
	if wr == nil {
		return step, nil
	}
	pvcRes, err := wr.ReconcilePVCReplace(ctx, h)
	if err != nil {
		return step, fmt.Errorf("pvc replace: %w", err)
	}
	if pvcRes.InProgress {
		step.InProgress = true
		step.Reason = reasonRecovery
		step.Message = pvcRes.Message
		return step, nil
	}
	bounceRes, err := wr.ReconcilePodRecovery(ctx, h)
	if err != nil {
		return step, fmt.Errorf("pod recovery: %w", err)
	}
	if bounceRes.Bounced {
		step.InProgress = true
		step.Reason = reasonRecovery
		step.Message = bounceRes.Message
		return step, nil
	}
	return step, nil
}

func jobsImage(opt sdktypes.PipelineOptions, h *cluster.Handle) string {
	jobsImage := strings.TrimSpace(opt.JobsImage)
	if jobsImage == "" && h != nil {
		jobsImage = strings.TrimSpace(h.Plat.Images.Jobs)
	}
	return jobsImage
}

func setProgressingSink(opt sdktypes.PipelineOptions, reason, msg string) {
	if opt.Sink != nil {
		_ = opt.Sink.SetProgressing(reason, msg, 0, 0)
	}
}

func setFailedSink(opt sdktypes.PipelineOptions, reason, msg string) {
	if opt.Sink != nil {
		_ = opt.Sink.SetFailed(reason, msg)
	}
}

// requeueResult merges pipeline ctrl.Result with requeue hints.
func requeueResult(res ctrl.Result) ctrl.Result {
	if res.IsZero() {
		res.Requeue = true
	}
	return res
}
