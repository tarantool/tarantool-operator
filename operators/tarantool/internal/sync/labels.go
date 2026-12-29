package sync

import "tarantool-operator/pkg/sdk/platform"

const (
	LabelClusterName = platform.LabelClusterName
	LabelGroupName   = platform.LabelGroup
)

// ClusterLabel returns platform cluster-name labels for a product cluster CR.
func ClusterLabel(clusterName string) map[string]string {
	return map[string]string{LabelClusterName: clusterName}
}
