package config

import (
	"context"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"tarantool-operator/pkg/sdk/cluster"
	sdkrestart "tarantool-operator/pkg/sdk/config/restart"
	"tarantool-operator/pkg/sdk/tt"
)

func reloadFileModeConfig(ctx context.Context, c client.Client, h *cluster.Handle) error {
	user := tt.ClientUserName(h.Plat.Credentials)
	pass, err := ResolveClientPassword(ctx, c, h)
	if err != nil {
		return err
	}
	return sdkrestart.ReloadFileMode(ctx, c, h, user, pass)
}
