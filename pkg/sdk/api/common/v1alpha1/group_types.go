package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// StorageTopology is shard×replica counts for a storage-like group CR (for example vshard storages).
type StorageTopology struct {
	Replicasets int32 `json:"replicasets"`
	Replicas    int32 `json:"replicas"`
}

// RoleTopology is replica count for a router-like group CR.
type RoleTopology struct {
	Replicas int32 `json:"replicas"`
}

// StorageGroupOverlay is shared storage group fields excluding cluster ref and topology counts.
type StorageGroupOverlay struct {
	Config            *NativeConfig           `json:"config,omitempty"`
	ReplicasetConfigs map[string]NativeConfig `json:"replicasetConfigs,omitempty"`
	InstanceConfigs   map[string]NativeConfig `json:"instanceConfigs,omitempty"`
	Persistence       *GroupPersistenceSpec   `json:"persistence,omitempty"`
	ScaleDownPolicy   ScaleDownPolicy         `json:"scaleDownPolicy,omitempty"`
	PodTemplate       *PodTemplateSpec        `json:"podTemplate,omitempty"`
}

// RoleGroupOverlay is shared router group fields excluding cluster ref and topology counts.
type RoleGroupOverlay struct {
	Config          *NativeConfig           `json:"config,omitempty"`
	InstanceConfigs map[string]NativeConfig `json:"instanceConfigs,omitempty"`
	// Service overrides managed router access Service for this group (TDB).
	// +optional
	Service     *ManagedServiceSpec `json:"service,omitempty"`
	PodTemplate *PodTemplateSpec    `json:"podTemplate,omitempty"`
}

// StorageGroupSpec is the full shared multi-CR storage group shape (compose in product types or use directly).
type StorageGroupSpec struct {
	ClusterRef          `json:",inline"`
	StorageTopology     `json:",inline"`
	StorageGroupOverlay `json:",inline"`
}

// RoleGroupSpec is the full shared multi-CR router group shape.
type RoleGroupSpec struct {
	ClusterRef       `json:",inline"`
	RoleTopology     `json:",inline"`
	RoleGroupOverlay `json:",inline"`
}

// StorageGroupStatus is readiness for a storage-like group CR.
type StorageGroupStatus struct {
	Replicasets   int32              `json:"replicasets,omitempty"`
	Replicas      int32              `json:"replicas,omitempty"`
	ReadyReplicas int32              `json:"readyReplicas,omitempty"`
	Conditions    []metav1.Condition `json:"conditions,omitempty"`
}

// RoleGroupStatus is readiness for a router-like group CR.
type RoleGroupStatus struct {
	Replicas      int32              `json:"replicas,omitempty"`
	ReadyReplicas int32              `json:"readyReplicas,omitempty"`
	Conditions    []metav1.Condition `json:"conditions,omitempty"`
}
