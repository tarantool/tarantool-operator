// Package pipeline orchestrates platform reconcile steps for any product CR.
// Products build cluster.Handle (adapt) and call Reconcile.
package pipeline

import (
	"context"

	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/log"

	"tarantool-operator/pkg/sdk/cluster"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

// Reconciler runs the shared platform pipeline.
type Reconciler struct {
	Options sdktypes.PipelineOptions
}

// Reconcile executes the platform control loop for a prepared Handle.
//
// Order (platform order):
//  1. restore early (scaffold → member Jobs; blocks while Jobs run)
//  2. workloads ReconcileAll + recovery gates
//  3. config publish → restore-creds → bootstrap
//  4. post: config restart → upgrade → rebalance → discover → backup
//  5. product addons (gRPC, scheduler, …)
func (r *Reconciler) Reconcile(ctx context.Context, h *cluster.Handle) (ctrl.Result, error) {
	opt, err := r.prepareOptions(h)
	if err != nil {
		return ctrl.Result{}, err
	}
	img := jobsImage(opt, h)
	// stopped names the phase that ended the pass, so a pass that ends without a
	// status change can still be traced with --zap-log-level=debug.
	stopped := "complete"
	log.FromContext(ctx).V(1).Info("pipeline pass started")
	defer func() {
		log.FromContext(ctx).V(1).Info("pipeline pass ended", "phase", stopped)
	}()

	if res, done, err := reconcileRestoreEarlyPhase(ctx, opt, h, img); done {
		stopped = "restore"
		return res, err
	}
	wr, res, done, err := reconcileWorkloadsPhase(ctx, opt, h)
	if done {
		stopped = "workloads"
		return res, err
	}
	if res, done, err := reconcileConfigPostPhase(ctx, opt, h, img, wr); done {
		stopped = "config-post"
		return res, err
	}
	if res, done, err := reconcileAddonsPhase(ctx, opt, h); done {
		stopped = "addons"
		return res, err
	}
	if wr != nil {
		if err := reportReady(ctx, opt, h); err != nil {
			stopped = "report-ready"
			return ctrl.Result{}, err
		}
	}
	return ctrl.Result{}, nil
}
