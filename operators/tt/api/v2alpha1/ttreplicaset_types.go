package v2alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
)

// TtReplicasetSpec defines one replicaset (shard/router pool) in a group.
type TtReplicasetSpec struct {
	ClusterName     string                           `json:"clusterName"`
	Group           string                           `json:"group"`
	Replicas        int32                            `json:"replicas"`
	Config          *commonv1.NativeConfig           `json:"config,omitempty"`
	InstanceConfigs map[string]commonv1.NativeConfig `json:"instanceConfigs,omitempty"`
	PodTemplate     *commonv1.PodTemplateSpec        `json:"podTemplate,omitempty"`
}

// TtReplicasetStatus reports replicaset readiness.
type TtReplicasetStatus struct {
	Replicas      int32              `json:"replicas,omitempty"`
	ReadyReplicas int32              `json:"readyReplicas,omitempty"`
	Conditions    []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:subresource:scale:specpath=.spec.replicas,statuspath=.status.replicas
// +kubebuilder:resource:shortName=ttrs
// +kubebuilder:printcolumn:name="Cluster",type=string,JSONPath=`.spec.clusterName`
// +kubebuilder:printcolumn:name="Group",type=string,JSONPath=`.spec.group`
// +kubebuilder:printcolumn:name="Replicas",type=integer,JSONPath=`.spec.replicas`
// +kubebuilder:printcolumn:name="Ready",type=integer,JSONPath=`.status.readyReplicas`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// TtReplicaset is one replicaset within a TtCluster group.
type TtReplicaset struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   TtReplicasetSpec   `json:"spec,omitempty"`
	Status TtReplicasetStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// TtReplicasetList contains a list of TtReplicaset.
type TtReplicasetList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []TtReplicaset `json:"items"`
}

func init() {
	SchemeBuilder.Register(&TtReplicaset{}, &TtReplicasetList{})
}
