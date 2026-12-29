package config

import (
	"context"
	"fmt"
	"strings"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/config/delivery"
	deliveryfile "tarantool-operator/pkg/sdk/config/delivery/file"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

func publishMode(h *cluster.Handle) string {
	return effectivePublishTarget(h).Mode
}

func effectivePublishTarget(h *cluster.Handle) sdktypes.PublishTarget {
	if h == nil {
		return sdktypes.PublishTarget{}
	}
	return h.Config.Publish
}

func (r *Reconciler) publishConfigYAML(ctx context.Context, h *cluster.Handle, yaml []byte) error {
	target := effectivePublishTarget(h)
	if strings.TrimSpace(target.Mode) != PublishModeFile {
		return fmt.Errorf("unsupported publish mode %q", target.Mode)
	}
	name := target.FileSecretName
	if name == "" {
		name = h.Name() + "-config"
	}
	pub := &deliveryfile.Publisher{
		Client:     r.Client,
		Scheme:     r.Scheme,
		Owner:      h.Object,
		SecretName: name,
		Namespace:  h.Namespace(),
	}
	return pub.Publish(ctx, delivery.Document{YAML: yaml})
}
