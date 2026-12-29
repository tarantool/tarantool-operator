package workload

import (
	"context"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/network"
)

func (r *Reconciler) networkRec() *network.Reconciler {
	return &network.Reconciler{Client: r.Client, Scheme: r.Scheme}
}

// ReconcileManagedServices ensures optional client/metrics/additional Services.
func (r *Reconciler) ReconcileManagedServices(ctx context.Context, h *cluster.Handle) error {
	return r.networkRec().ReconcileManagedServices(ctx, h)
}

func routerHeadlessEnabled(h *cluster.Handle) bool {
	return network.RouterHeadlessEnabled(h)
}

func storageHeadlessEnabled(h *cluster.Handle) bool {
	return network.StorageHeadlessEnabled(h)
}

func routerHeadlessAnnotations(h *cluster.Handle) map[string]string {
	return network.RouterHeadlessAnnotations(h)
}

func storageHeadlessAnnotations(h *cluster.Handle) map[string]string {
	return network.StorageHeadlessAnnotations(h)
}

func (r *Reconciler) ensureHeadlessService(
	ctx context.Context,
	h *cluster.Handle,
	name string,
	selector map[string]string,
	port int32,
	portName string,
	withMetrics bool,
	annotations map[string]string,
) error {
	return r.networkRec().EnsureHeadlessService(ctx, h, name, selector, port, portName, withMetrics, annotations)
}

func (r *Reconciler) deleteOwnedService(ctx context.Context, h *cluster.Handle, name string) error {
	return r.networkRec().DeleteOwnedService(ctx, h, name)
}
