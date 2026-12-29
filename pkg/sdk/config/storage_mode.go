package config

import (
	"fmt"
	"strings"

	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
)

// ConfigDeliveryMode returns config delivery type (file).
func ConfigDeliveryMode(d commonv1.ConfigDeliverySpec) string {
	return strings.TrimSpace(d.Type)
}

// ValidateImmutableConfigDelivery denies changing delivery type on update.
func ValidateImmutableConfigDelivery(old, cur commonv1.ConfigDeliverySpec) error {
	oldMode, curMode := ConfigDeliveryMode(old), ConfigDeliveryMode(cur)
	if oldMode == "" || curMode == "" || oldMode == curMode {
		return nil
	}
	return fmt.Errorf("spec.configDelivery.type is immutable (was %q, cannot change to %q)", oldMode, curMode)
}
