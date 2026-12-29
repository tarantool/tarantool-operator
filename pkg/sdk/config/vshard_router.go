package config

import (
	"context"
	"fmt"
	sdknaming "tarantool-operator/pkg/sdk/naming"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/iproto"
	"tarantool-operator/pkg/sdk/tt"
	"tarantool-operator/pkg/sdk/vshard"
)

func ConnectClusterRouter(ctx context.Context, c client.Client, h *cluster.Handle) (*iproto.Client, error) {
	user := tt.ClientUserName(h.Plat.Credentials)
	pass, err := ResolveClientPassword(ctx, c, h)
	if err != nil {
		return nil, err
	}
	tlsCfg, err := iproto.LoadTLS(ctx, c, h)
	if err != nil {
		return nil, fmt.Errorf("vshard tls: %w", err)
	}
	defer tlsCfg.Release()

	addr := fmt.Sprintf("%s:%d", sdknaming.RouterHost(h.Namespace()), tt.DefaultAppPort)
	params := vshard.ConnectParams{Address: addr, User: user, Password: pass}
	if tlsCfg != nil && tlsCfg.Enabled {
		params.TLS = tlsCfg
	}
	return vshard.Connect(ctx, params)
}
