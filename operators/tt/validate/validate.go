package validate

import (
	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	"tarantool-operator/pkg/sdk/config"
)

func ValidateTtClusterSpec(spec ttv2alpha1.TtClusterSpec) error {
	return config.ValidateConfigDelivery(spec.ConfigDelivery)
}

// ValidateTtClusterUpdate enforces immutable fields on update.
func ValidateTtClusterUpdate(old, cur ttv2alpha1.TtClusterSpec) error {
	return config.ValidateImmutableConfigDelivery(old.ConfigDelivery, cur.ConfigDelivery)
}
