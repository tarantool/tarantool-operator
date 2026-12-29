// Package restart applies config change plans (L7c): iproto reload and rolling recreate.
package restart

import (
	"context"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/iproto"
)

// ReloadFileMode calls config:reload() on all Running instances (CE file delivery).
func ReloadFileMode(ctx context.Context, c client.Client, h *cluster.Handle, user, pass string) error {
	return iproto.ReloadAllRunning(ctx, c, h, user, pass)
}
