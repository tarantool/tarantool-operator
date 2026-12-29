package v2alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
)

// TtClusterSpec defines a generic Tarantool 3 cluster (global + group config scopes).
type TtClusterSpec struct {
	CredentialsSecret string                      `json:"credentialsSecret,omitempty"`
	ConfigDelivery    commonv1.ConfigDeliverySpec `json:"configDelivery"`
	Config            *commonv1.NativeConfig      `json:"config,omitempty"`
}

// TtClusterStatus is aggregate cluster status (single publish + fingerprint).
type TtClusterStatus struct {
	Phase                    string                        `json:"phase,omitempty"`
	Ready                    bool                          `json:"ready,omitempty"`
	ConfigPublishFingerprint string                        `json:"configPublishFingerprint,omitempty"`
	Groups                   []commonv1.GroupStatus        `json:"groups,omitempty"`
	Replicasets              []commonv1.GroupReplicaStatus `json:"replicasets,omitempty"`
	Conditions               []metav1.Condition            `json:"conditions,omitempty"`
	// Failure explains why the cluster is not Ready. It is unset while the pipeline makes progress.
	Failure *commonv1.FailureStatus `json:"failure,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=ttc
// +kubebuilder:printcolumn:name="Ready",type=boolean,JSONPath=`.status.ready`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// TtCluster is the generic Tarantool 3 cluster resource.
type TtCluster struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   TtClusterSpec   `json:"spec,omitempty"`
	Status TtClusterStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// TtClusterList contains a list of TtCluster.
type TtClusterList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []TtCluster `json:"items"`
}

func init() {
	SchemeBuilder.Register(&TtCluster{}, &TtClusterList{})
}
