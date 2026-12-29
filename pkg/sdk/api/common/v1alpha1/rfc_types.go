package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// NativeConfig is a native Tarantool 3 config fragment (YAML-equivalent JSON).
// +kubebuilder:validation:Schemaless
// +kubebuilder:validation:Type=object
// +kubebuilder:pruning:PreserveUnknownFields
type NativeConfig struct {
	// +kubebuilder:validation:Schemaless
	// +kubebuilder:validation:Type=object
	// +kubebuilder:pruning:PreserveUnknownFields
	runtime.RawExtension `json:",inline"`
}

// ConfigDeliverySpec selects how instances receive configuration (TtCluster).
type ConfigDeliverySpec struct {
	// +kubebuilder:validation:Enum=file
	// file is the only supported mode.
	Type string `json:"type"`
}

// ConfigStorageSpec selects where the cluster config is stored (TarantoolCluster).
type ConfigStorageSpec struct {
	File *FileConfigStorageSpec `json:"file,omitempty"`
}

// FileConfigStorageSpec stores the full config in a Kubernetes Secret and ConfigMap.
type FileConfigStorageSpec struct{}

// GroupPersistenceSpec is per-group data/wal PVC sizing.
type GroupPersistenceSpec struct {
	Data *VolumeClaimTemplateSpec `json:"data,omitempty"`
	Wal  *VolumeClaimTemplateSpec `json:"wal,omitempty"`
}

// VolumeClaimTemplateSpec is a PVC template for a group.
type VolumeClaimTemplateSpec struct {
	Size             string `json:"size"`
	StorageClassName string `json:"storageClassName,omitempty"`
}

// ScaleDownPolicy controls shard/group removal behavior.
// +kubebuilder:validation:Enum=Drain;Forbid;Force
type ScaleDownPolicy string

const (
	ScaleDownPolicyDrain  ScaleDownPolicy = "Drain"
	ScaleDownPolicyForbid ScaleDownPolicy = "Forbid"
	ScaleDownPolicyForce  ScaleDownPolicy = "Force"
)

// PodTemplateSpec is strategic-merge patch base for workload pods (RFC §2).
type PodTemplateSpec struct {
	// +kubebuilder:pruning:PreserveUnknownFields
	corev1.PodTemplateSpec `json:",inline"`
	// VolumeClaimTemplates override PVC sizing for this group/replicaset (RFC D.3).
	VolumeClaimTemplates []corev1.PersistentVolumeClaim `json:"volumeClaimTemplates,omitempty"`
}

// FailureStatus explains the failure that stops a cluster from becoming Ready.
// The operator sets it when a pipeline step fails and clears it on the next
// step that makes progress.
type FailureStatus struct {
	// Reason is a stable CamelCase identifier of the failing step.
	Reason string `json:"reason"`
	// Message is the error text without the fix hint.
	Message string `json:"message,omitempty"`
	// Fix is one actionable next step.
	Fix string `json:"fix,omitempty"`
	// ObjectKind and ObjectName name the Kubernetes object at fault, when known.
	ObjectKind string `json:"objectKind,omitempty"`
	ObjectName string `json:"objectName,omitempty"`
}

// ClusterRef links a resource to its parent cluster by name.
type ClusterRef struct {
	ClusterName string `json:"clusterName"`
}

// GroupReplicaStatus is per-replicaset status on TtCluster.
type GroupReplicaStatus struct {
	Name          string `json:"name,omitempty"`
	Group         string `json:"group,omitempty"`
	Replicas      int32  `json:"replicas,omitempty"`
	ReadyReplicas int32  `json:"readyReplicas,omitempty"`
}

// GroupStatus is aggregate status per config group.
type GroupStatus struct {
	Name          string `json:"name,omitempty"`
	ReadyReplicas int32  `json:"readyReplicas,omitempty"`
	Replicas      int32  `json:"replicas,omitempty"`
}
