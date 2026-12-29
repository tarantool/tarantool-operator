package config

import (
	"fmt"
	"strings"

	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
)

// ValidateConfigDelivery allows only the file delivery mode.
// An empty type means file.
func ValidateConfigDelivery(spec commonv1.ConfigDeliverySpec) error {
	mode := strings.TrimSpace(spec.Type)
	if mode == "" || mode == PublishModeFile {
		return nil
	}
	switch mode {
	case "etcd", "tarantool":
		return fmt.Errorf("configDelivery.type %q requires Tarantool Enterprise Edition, only %q is supported", mode, PublishModeFile)
	default:
		return fmt.Errorf("configDelivery.type %q is not supported, only %q is supported", mode, PublishModeFile)
	}
}
