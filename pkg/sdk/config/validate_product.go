package config

import (
	"context"
	"fmt"

	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
	sdkgoconf "tarantool-operator/pkg/sdk/config/goconf"
)

// ValidateConfigStoragePresent requires the file backend.
func ValidateConfigStoragePresent(cs commonv1.ConfigStorageSpec) error {
	if cs.File == nil {
		return fmt.Errorf("spec.configStorage.file is required")
	}
	return nil
}

// ValidateProductNativeConfig validates a product-level native config fragment when set.
func ValidateProductNativeConfig(ctx context.Context, native *commonv1.NativeConfig, imageTag string) error {
	if native == nil {
		return nil
	}
	hier, err := ParseNativeConfigHierarchy(&native.RawExtension)
	if err != nil {
		return err
	}
	sources := hierarchyCollectorNamedMaps(hier)
	if len(sources) == 0 {
		return nil
	}
	if err := sdkgoconf.ValidateFromMapsVersion(ctx, sources, SchemaVersionForImageTag(imageTag)); err != nil {
		return WrapValidationError(err)
	}
	return nil
}
