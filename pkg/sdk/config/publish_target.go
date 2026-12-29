package config

import (
	"strings"

	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

// PublishTargetFromConfigStorage maps product configStorage + TtCluster delivery into SDK publish target.
func PublishTargetFromConfigStorage(clusterName, configDeliveryType string, cs commonv1.ConfigStorageSpec) sdktypes.PublishTarget {
	out := sdktypes.PublishTarget{}
	if clusterName != "" {
		out.FileSecretName = clusterName + "-config"
	}
	if t := strings.TrimSpace(configDeliveryType); t != "" {
		out.Mode = t
	}
	if cs.File != nil {
		out.Mode = "file"
	}
	if out.Mode == "" {
		out.Mode = "file"
	}
	return out
}
