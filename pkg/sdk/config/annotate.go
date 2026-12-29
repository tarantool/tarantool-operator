package config

import (
	"context"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"tarantool-operator/pkg/sdk/cluster"
)

func annotateFingerprint(ctx context.Context, c client.Client, h *cluster.Handle, key, value string) error {
	return cluster.PatchHandleAnnotation(ctx, c, h, key, value)
}
