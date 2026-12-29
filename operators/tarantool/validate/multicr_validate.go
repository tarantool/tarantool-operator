package validate

import (
	"context"

	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
	"tarantool-operator/pkg/sdk/config"
)

func ValidateTarantoolClusterSpec(ctx context.Context, spec tarantoolv1alpha1.TarantoolClusterSpec, imageTag string) error {
	if err := config.ValidateConfigStoragePresent(spec.ConfigStorage); err != nil {
		return err
	}
	return config.ValidateProductNativeConfig(ctx, spec.Config, imageTag)
}
