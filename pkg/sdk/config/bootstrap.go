package config

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/platform"
	"tarantool-operator/pkg/sdk/vshard"
)

const AnnotationBootstrapDone = platform.AnnBootstrapDone

// bootstrapRouter runs vshard bootstrap on the cluster router (overridable in tests).
var bootstrapRouter = func(ctx context.Context, h *cluster.Handle, c client.Client) error {
	cli, err := ConnectClusterRouter(ctx, c, h)
	if err != nil {
		return err
	}
	defer func() { _ = cli.Close() }()
	if err := vshard.WaitRouterRunning(ctx, cli); err != nil {
		return err
	}
	return vshard.Bootstrap(ctx, cli)
}

// ReconcileBootstrap runs vshard bootstrap via iproto when topology fingerprint changes.
func (r *Reconciler) ReconcileBootstrap(ctx context.Context, h *cluster.Handle, _ string) (bool, error) {
	fp := TopologyFingerprint(h)
	anns := h.Object.GetAnnotations()
	if anns != nil && anns[AnnotationBootstrapDone] == fp {
		return false, nil
	}

	err := bootstrapRouter(ctx, h, r.Client)
	if err != nil {
		if isBootstrapRetryable(err) {
			// Not an error yet, but it must be visible: a router that can never be
			// reached would otherwise look like a bootstrap that is just slow.
			log.FromContext(ctx).Info("vshard bootstrap is not ready, will retry", "error", err.Error())
			return true, nil
		}
		return false, fmt.Errorf("vshard bootstrap: %w", err)
	}
	if err := annotateFingerprint(ctx, r.Client, h, AnnotationBootstrapDone, fp); err != nil {
		return false, err
	}
	return false, nil
}

func isBootstrapRetryable(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, sub := range []string{
		"connect", "connection refused", "no such host", "i/o timeout",
		"router not ready", "router status", "not connected",
		// vshard.router has no bootstrap function while the router reloads its config.
		"attempt to call field 'bootstrap'",
	} {
		if strings.Contains(msg, sub) {
			return true
		}
	}
	return false
}
