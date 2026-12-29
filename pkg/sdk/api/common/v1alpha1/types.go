package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
)

// ImageSpec is a container image repository + tag.
type ImageSpec struct {
	Repository string `json:"repository,omitempty"`
	Tag        string `json:"tag,omitempty"`
}

// StoragePersistence is storage PVC size/class plus optional WAL volume.
type StoragePersistence struct {
	Enabled    *bool  `json:"enabled,omitempty"`
	VolumeSize string `json:"volumeSize,omitempty"`
	// StorageClassName is preferred; StorageClass is accepted for chart parity.
	StorageClassName string          `json:"storageClassName,omitempty"`
	StorageClass     string          `json:"storageClass,omitempty"`
	WAL              *WALPersistence `json:"wal,omitempty"`
}

// WALPersistence is a dedicated WAL volume.
type WALPersistence struct {
	Enabled          *bool  `json:"enabled,omitempty"`
	VolumeSize       string `json:"volumeSize,omitempty"`
	StorageClassName string `json:"storageClassName,omitempty"`
	StorageClass     string `json:"storageClass,omitempty"`
}

// TLSSpec is managed server TLS (cert-manager / BYO Secret mount + iproto.ssl).
type TLSSpec struct {
	Enabled        *bool  `json:"enabled,omitempty"`
	ExistingSecret string `json:"existingSecret,omitempty"`
	MountPath      string `json:"mountPath,omitempty"`
}

// ManagedServicesSpec configures operator-owned Services for router/storage/metrics.
type ManagedServicesSpec struct {
	// Router is the client-facing Service selecting router pods.
	// Default disabled when omitted so existing clusters keep only headless DNS.
	// +optional
	Router *ManagedServiceSpec `json:"router,omitempty"`
	// RouterHeadless controls the router headless Service (Pod subdomain / DNS). Default enabled.
	// +optional
	RouterHeadless *ManagedServiceToggleSpec `json:"routerHeadless,omitempty"`
	// StorageHeadless controls per-shard storage headless Services. Default enabled.
	// +optional
	StorageHeadless *ManagedServiceToggleSpec `json:"storageHeadless,omitempty"`
	// Metrics creates a metrics Service selecting router pods (Prometheus). Default disabled.
	// +optional
	Metrics *ManagedServiceSpec `json:"metrics,omitempty"`
	// ServiceMonitor creates a Prometheus Operator ServiceMonitor for the metrics Service.
	// Requires metrics.enabled and Prometheus Operator CRD in the cluster.
	// +optional
	ServiceMonitor *ServiceMonitorSpec `json:"serviceMonitor,omitempty"`
	// PrometheusRule creates alert rules for the cluster metrics target.
	// Requires metrics.enabled and Prometheus Operator CRD in the cluster.
	// +optional
	PrometheusRule *PrometheusRuleSpec `json:"prometheusRule,omitempty"`
	// Additional defines extra operator-owned Services (e.g. LoadBalancer on routers).
	// +optional
	Additional []AdditionalManagedServiceSpec `json:"additional,omitempty"`
}

// ManagedServiceSpec is an enableable Service with type and annotations.
type ManagedServiceSpec struct {
	// Enabled defaults depend on the field (router/metrics: false when nil).
	// +optional
	Enabled *bool `json:"enabled,omitempty"`
	// Type is ClusterIP (default), NodePort, or LoadBalancer. Not Headless.
	// +optional
	// +kubebuilder:validation:Enum=ClusterIP;NodePort;LoadBalancer
	Type string `json:"type,omitempty"`
	// Annotations are set on the Service (merged; operator may overwrite reserved keys later).
	// +optional
	Annotations map[string]string `json:"annotations,omitempty"`
}

// ServiceMonitorSpec configures a Prometheus Operator ServiceMonitor for router metrics.
type ServiceMonitorSpec struct {
	// Enabled defaults to false when nil.
	// +optional
	Enabled *bool `json:"enabled,omitempty"`
	// Interval is the scrape interval (default 30s).
	// +optional
	Interval string `json:"interval,omitempty"`
	// ScrapePath is the HTTP metrics path (default /metrics).
	// +optional
	ScrapePath string `json:"scrapePath,omitempty"`
	// Labels are set on the ServiceMonitor object.
	// +optional
	Labels map[string]string `json:"labels,omitempty"`
	// Annotations are set on the ServiceMonitor object.
	// +optional
	Annotations map[string]string `json:"annotations,omitempty"`
	// Scheme is http or https (default https when cluster TLS is enabled).
	// +optional
	Scheme string `json:"scheme,omitempty"`
}

// PrometheusRuleSpec configures a Prometheus Operator PrometheusRule for cluster alerts.
type PrometheusRuleSpec struct {
	// Enabled defaults to false when nil.
	// +optional
	Enabled *bool `json:"enabled,omitempty"`
	// Labels are set on the PrometheusRule object.
	// +optional
	Labels map[string]string `json:"labels,omitempty"`
	// Annotations are set on the PrometheusRule object.
	// +optional
	Annotations map[string]string `json:"annotations,omitempty"`
}

// ManagedServiceToggleSpec enables/disables a DNS headless Service and its annotations.
type ManagedServiceToggleSpec struct {
	// Enabled defaults to true when nil.
	// +optional
	Enabled *bool `json:"enabled,omitempty"`
	// +optional
	Annotations map[string]string `json:"annotations,omitempty"`
}

// AdditionalManagedServiceSpec is an extra Service owned by the operator.
type AdditionalManagedServiceSpec struct {
	// Name is Service metadata.name (DNS-1123 label).
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	Name string `json:"name"`
	// SelectorType selects pods: router or storage.
	// +kubebuilder:validation:Enum=router;storage
	SelectorType string `json:"selectorType"`
	// Type is ClusterIP (default), NodePort, or LoadBalancer.
	// +optional
	// +kubebuilder:validation:Enum=ClusterIP;NodePort;LoadBalancer
	Type string `json:"type,omitempty"`
	// +optional
	Annotations map[string]string `json:"annotations,omitempty"`
}

// CredentialsSpec holds client and portal warehouse accounts.
type CredentialsSpec struct {
	ClientUser *ClientUserSpec `json:"clientUser,omitempty"`
	// Users are portal warehouse accounts rendered into Tarantool credentials.users
	// (in addition to clientUser / admin). Key = username.
	// +optional
	Users map[string]CredentialUserSpec `json:"users,omitempty"`
}

// ClientUserSpec identifies the app client user. Password must come from a Secret —
// never embed plaintext in the CR Spec (audit logs / multi-tenant).
type ClientUserSpec struct {
	Name string `json:"name,omitempty"`
	// PasswordSecretRef selects Secret data key with the password (default key: password).
	PasswordSecretRef *corev1.SecretKeySelector `json:"passwordSecretRef,omitempty"`
}

// CredentialUserSpec is one Tarantool credentials.users entry from the portal.
type CredentialUserSpec struct {
	// PasswordSecretRef selects Secret data key with the password (default key: password).
	PasswordSecretRef *corev1.SecretKeySelector `json:"passwordSecretRef,omitempty"`
	// Roles are Tarantool roles (e.g. super). Empty with Privileges for read-only users.
	// +optional
	Roles []string `json:"roles,omitempty"`
	// Privileges are Tarantool privilege grants when roles are empty (readOnly).
	// +optional
	Privileges []CredentialPrivilege `json:"privileges,omitempty"`
}

// CredentialPrivilege maps to Tarantool credentials.users.*.privileges entries.
type CredentialPrivilege struct {
	Permissions []string `json:"permissions,omitempty"`
	Universe    *bool    `json:"universe,omitempty"`
	Spaces      []string `json:"spaces,omitempty"`
}

// PlacementSpec is shared node placement (nodeSelector / tolerations / affinity).
// Embed with `json:",inline"` on role/topology structs to keep a flat CRD shape.
type PlacementSpec struct {
	NodeSelector map[string]string   `json:"nodeSelector,omitempty"`
	Tolerations  []corev1.Toleration `json:"tolerations,omitempty"`
	Affinity     *corev1.Affinity    `json:"affinity,omitempty"`
}
