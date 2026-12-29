package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
)

// TarantoolClusterSpec is TarantoolDB cluster-wide settings (RFC product layer).
type TarantoolClusterSpec struct {
	Image             commonv1.ImageSpec           `json:"image"`
	CredentialsSecret string                       `json:"credentialsSecret,omitempty"`
	Credentials       *commonv1.CredentialsSpec    `json:"credentials,omitempty"`
	ConfigStorage     commonv1.ConfigStorageSpec   `json:"configStorage"`
	Config            *commonv1.NativeConfig       `json:"config,omitempty"`
	TLS               *commonv1.TLSSpec            `json:"tls,omitempty"`
	TrustBundle       *corev1.LocalObjectReference `json:"trustBundle,omitempty"`
	// Spaces desired state (Phase 4). Applied via Job when fingerprint changes.
	Spaces []SpaceSpec `json:"spaces,omitempty"`
	// ExternalReplication describes optional async replication targets (Phase 4).
	ExternalReplication *ExternalReplicationSpec `json:"externalReplication,omitempty"`
	// JobsImage overrides the tt/curl/kubectl image used for backup/restore/spaces Jobs.
	JobsImage string `json:"jobsImage,omitempty"`
	// Backup configures full (box.backup) scheduled backup (mapped to OpsDesire).
	Backup *BackupSpec `json:"backup,omitempty"`
}

// BackupSpec is full-only backup intent (mapped to OpsDesire via adapt).
type BackupSpec struct {
	Enabled     bool   `json:"enabled,omitempty"`
	Schedule    string `json:"schedule,omitempty"`
	Destination string `json:"destination,omitempty"`
	S3SecretRef string `json:"s3SecretRef,omitempty"`
	Retention   int32  `json:"retention,omitempty"`
}

// TarantoolClusterStatus mirrors TtCluster aggregate view for product users.
type TarantoolClusterStatus struct {
	Phase                    string                        `json:"phase,omitempty"`
	Ready                    bool                          `json:"ready,omitempty"`
	ConfigPublishFingerprint string                        `json:"configPublishFingerprint,omitempty"`
	Groups                   []commonv1.GroupStatus        `json:"groups,omitempty"`
	Replicasets              []commonv1.GroupReplicaStatus `json:"replicasets,omitempty"`
	// SpacesFingerprint is hash/fingerprint of applied spaces.
	SpacesFingerprint string `json:"spacesFingerprint,omitempty"`
	// ExternalReplicationReady reports whether endpoints are configured.
	ExternalReplicationReady bool               `json:"externalReplicationReady,omitempty"`
	Conditions               []metav1.Condition `json:"conditions,omitempty"`
	// Failure mirrors the TtCluster failure: reason, message, fix and the object at fault.
	Failure *commonv1.FailureStatus `json:"failure,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=tdbc
// +kubebuilder:printcolumn:name="Ready",type=boolean,JSONPath=`.status.ready`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// TarantoolCluster is the TarantoolDB cluster resource (product layer over TtCluster).
type TarantoolCluster struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   TarantoolClusterSpec   `json:"spec,omitempty"`
	Status TarantoolClusterStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// TarantoolClusterList contains a list of TarantoolCluster.
type TarantoolClusterList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []TarantoolCluster `json:"items"`
}

// TarantoolStorageSpec is one storage group (name = groups.<name> in config).
type TarantoolStorageSpec struct {
	commonv1.ClusterRef          `json:",inline"`
	commonv1.StorageTopology     `json:",inline"`
	commonv1.StorageGroupOverlay `json:",inline"`
}

// TarantoolStorageStatus reports group readiness.
type TarantoolStorageStatus struct {
	commonv1.StorageGroupStatus `json:",inline"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:subresource:scale:specpath=.spec.replicasets,statuspath=.status.replicasets
// +kubebuilder:resource:shortName=tdbs
// +kubebuilder:printcolumn:name="Cluster",type=string,JSONPath=`.spec.clusterName`
// +kubebuilder:printcolumn:name="Replicasets",type=integer,JSONPath=`.spec.replicasets`
// +kubebuilder:printcolumn:name="Replicas",type=integer,JSONPath=`.spec.replicas`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// TarantoolStorage is one storage group in a TarantoolCluster.
type TarantoolStorage struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   TarantoolStorageSpec   `json:"spec,omitempty"`
	Status TarantoolStorageStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// TarantoolStorageList contains a list of TarantoolStorage.
type TarantoolStorageList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []TarantoolStorage `json:"items"`
}

// TarantoolRoutersSpec is one router group.
type TarantoolRoutersSpec struct {
	commonv1.ClusterRef       `json:",inline"`
	commonv1.RoleTopology     `json:",inline"`
	commonv1.RoleGroupOverlay `json:",inline"`
}

// TarantoolRoutersStatus reports router group readiness.
type TarantoolRoutersStatus struct {
	commonv1.RoleGroupStatus `json:",inline"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:subresource:scale:specpath=.spec.replicas,statuspath=.status.replicas
// +kubebuilder:resource:shortName=tdbr
// +kubebuilder:printcolumn:name="Cluster",type=string,JSONPath=`.spec.clusterName`
// +kubebuilder:printcolumn:name="Replicas",type=integer,JSONPath=`.spec.replicas`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// TarantoolRouters is one router group in a TarantoolCluster.
type TarantoolRouters struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   TarantoolRoutersSpec   `json:"spec,omitempty"`
	Status TarantoolRoutersStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// TarantoolRoutersList contains a list of TarantoolRouters.
type TarantoolRoutersList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []TarantoolRouters `json:"items"`
}

// TarantoolBackupSpec is a one-shot backup.
type TarantoolBackupSpec struct {
	commonv1.ClusterRef `json:",inline"`
	Destination         string `json:"destination"`
	S3SecretRef         string `json:"s3SecretRef"`
}

// TarantoolBackupStatus reports backup job outcome.
type TarantoolBackupStatus struct {
	Phase      string             `json:"phase,omitempty"`
	JobName    string             `json:"jobName,omitempty"`
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=tdbb

// TarantoolBackup is a one-shot backup for a TarantoolCluster.
type TarantoolBackup struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   TarantoolBackupSpec   `json:"spec,omitempty"`
	Status TarantoolBackupStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// TarantoolBackupList contains a list of TarantoolBackup.
type TarantoolBackupList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []TarantoolBackup `json:"items"`
}

// TarantoolRestoreSpec is a one-shot restore action.
type TarantoolRestoreSpec struct {
	commonv1.ClusterRef `json:",inline"`
	Destination         string `json:"destination"`
	S3SecretRef         string `json:"s3SecretRef"`
	Archive             string `json:"archive,omitempty"`
	Kind                string `json:"kind,omitempty"`
	IncludeWal          *bool  `json:"includeWal,omitempty"`
}

// TarantoolRestoreStatus reports restore job outcome (not desired state on cluster).
type TarantoolRestoreStatus struct {
	Phase            string             `json:"phase,omitempty"`
	JobName          string             `json:"jobName,omitempty"`
	Fingerprint      string             `json:"fingerprint,omitempty"`
	CredsFingerprint string             `json:"credsFingerprint,omitempty"`
	Conditions       []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=tdbrs

// TarantoolRestore is a one-shot restore for a TarantoolCluster.
type TarantoolRestore struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   TarantoolRestoreSpec   `json:"spec,omitempty"`
	Status TarantoolRestoreStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// TarantoolRestoreList contains a list of TarantoolRestore.
type TarantoolRestoreList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []TarantoolRestore `json:"items"`
}

func init() {
	SchemeBuilder.Register(
		&TarantoolCluster{}, &TarantoolClusterList{},
		&TarantoolStorage{}, &TarantoolStorageList{},
		&TarantoolRouters{}, &TarantoolRoutersList{},
		&TarantoolBackup{}, &TarantoolBackupList{},
		&TarantoolRestore{}, &TarantoolRestoreList{},
	)
}
