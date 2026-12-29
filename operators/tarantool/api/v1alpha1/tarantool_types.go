// Package v1alpha1 contains API Schema definitions for the tarantool v1alpha1 API group.
package v1alpha1

import (
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
	"tarantool-operator/pkg/sdk/platform"
)

// Shared nested CRD types (aliases → pkg/sdk/api/common/v1alpha1).
// +kubebuilder:object:generate=false
type ImageSpec = commonv1.ImageSpec

// +kubebuilder:object:generate=false
type StoragePersistence = commonv1.StoragePersistence

// +kubebuilder:object:generate=false
type WALPersistence = commonv1.WALPersistence

// +kubebuilder:object:generate=false
type TLSSpec = commonv1.TLSSpec

// +kubebuilder:object:generate=false
type ManagedServicesSpec = commonv1.ManagedServicesSpec

// +kubebuilder:object:generate=false
type ManagedServiceSpec = commonv1.ManagedServiceSpec

// +kubebuilder:object:generate=false
type ManagedServiceToggleSpec = commonv1.ManagedServiceToggleSpec

// +kubebuilder:object:generate=false
type AdditionalManagedServiceSpec = commonv1.AdditionalManagedServiceSpec

// +kubebuilder:object:generate=false
type ServiceMonitorSpec = commonv1.ServiceMonitorSpec

// +kubebuilder:object:generate=false
type PrometheusRuleSpec = commonv1.PrometheusRuleSpec

// +kubebuilder:object:generate=false
type CredentialsSpec = commonv1.CredentialsSpec

// +kubebuilder:object:generate=false
type ClientUserSpec = commonv1.ClientUserSpec

// +kubebuilder:object:generate=false
type CredentialUserSpec = commonv1.CredentialUserSpec

// +kubebuilder:object:generate=false
type CredentialPrivilege = commonv1.CredentialPrivilege

// +kubebuilder:object:generate=false
type PlacementSpec = commonv1.PlacementSpec

const (
	Group   = "tarantool.example.org"
	Version = "v1alpha1"

	LabelAppName    = "app.kubernetes.io/name"
	LabelAppNameVal = "tarantool"
	LabelInstance   = "app.kubernetes.io/instance"
	LabelPartOf     = "tarantool.example.org/part-of"

	// LabelTrustBundle marks a BYO CA bundle Secret for auto-reload watches.
	LabelTrustBundle    = "tarantool.example.org/trust-bundle"
	LabelTrustBundleVal = "true"

	// LabelVShardRole marks designated primary vs replica.
	LabelVShardRole   = "tarantool.example.org/vshard-role"
	VShardRolePrimary = "primary"
	VShardRoleReplica = "replica"

	// AnnotationReconciliationLoop: value "disabled" skips reconcile.
	AnnotationReconciliationLoop = platform.AnnReconciliationLoop
	ReconciliationDisabled       = platform.ReconciliationDisabled

	// AnnotationPVCUnusable marks a PVC that must not be attached/recreated blindly.
	AnnotationPVCUnusable = "tarantool.example.org/pvc-unusable"

	ConditionReady       = "Ready"
	ConditionProgressing = "Progressing"
	ConditionDegraded    = "Degraded"
	ConditionRebalancing = "Rebalancing"
	ConditionUpgrading   = "Upgrading"

	PhasePending         = "Pending"
	PhaseRunning         = "Running"
	PhaseRebalancing     = "Rebalancing"
	PhaseUpgrading       = "Upgrading"
	PhaseFailed          = "Failed"
	PhaseProgressing     = "Progressing"
	PhaseReconcilePaused = "ReconcilePaused"

	RebalancePhaseIdle           = ""
	RebalancePhasePending        = "Pending"
	RebalancePhaseRunning        = "Running"
	RebalancePhaseWaitingHealthy = "WaitingHealthy"
	RebalancePhaseApplied        = "Applied"

	PrimaryUpdateMethodRestart    = "restart"
	PrimaryUpdateMethodSwitchover = "switchover"

	RestorePhaseIdle      = "Idle"
	RestorePhasePending   = "Pending"
	RestorePhaseRunning   = "Running"
	RestorePhaseSucceeded = "Succeeded"
	RestorePhaseFailed    = "Failed"

	// PVCRetentionRetain keeps PVCs after cluster delete (strip ownerRefs).
	PVCRetentionRetain = "retain"
	// PVCRetentionDelete lets ownerRef GC remove PVCs with the cluster.
	PVCRetentionDelete = "delete"

	// ScaleDownPolicyForbid refuses deleting surplus storage pods (default).
	ScaleDownPolicyForbid = "Forbid"
	// ScaleDownPolicyForce allows orphan storage pod deletion (data risk).
	ScaleDownPolicyForce = "Force"

	// AnnotationAllowScaleDown=true permits one-shot storage scale-down when policy is Forbid.
	AnnotationAllowScaleDown = "tarantool.example.org/allow-scale-down"

	// AnnotationRestoreDone records last applied restore fingerprint (dest|archive).
	AnnotationRestoreDone = "tarantool.example.org/restore-fingerprint"

	// AnnotationRestoreCredsDone records that Secret passwords were force-applied
	// into box after restore (same fingerprint as AnnotationRestoreDone).
	AnnotationRestoreCredsDone = "tarantool.example.org/restore-creds-fingerprint"

	// AnnotationRestoreRetry forces one recreate of a Failed restore Job when value
	// equals the current restore fingerprint (dest|secret|archive). Cleared after delete.
	AnnotationRestoreRetry = "tarantool.example.org/restore-retry"

	// AnnotationPVCReplace requests controlled delete of a Lost/unusable PVC + pod so
	// cntdb can recreate an empty volume and rejoin from peers (not S3 restore).
	AnnotationPVCReplace = "tarantool.example.org/pvc-replace"

	// AnnotationExtReplDone records last successful external-replication Job fingerprint.
	AnnotationExtReplDone = "tarantool.example.org/ext-replication-fingerprint"

	// AnnotationPodBounceAt is RFC3339 timestamp of the last OnFailure pod bounce (rate limit).
	AnnotationPodBounceAt = "tarantool.example.org/pod-bounce-at"

	ExtReplStrategyDeclareOnly = "declareOnly"
	ExtReplStrategyPeerInShard = "peerInShard"
	ExtReplStrategySideGroup   = "sideGroup"
	ExtReplStrategyApplyJob    = "applyJob"

	PodRecoveryModeOnFailure = "OnFailure"
)

// SpaceSpec is a declarative space definition applied by the operator Job.
type SpaceSpec struct {
	Name   string `json:"name"`
	Engine string `json:"engine,omitempty"`
	// Format is reserved; not applied by the Job yet (needs approved TDB schema path).
	Format string `json:"format,omitempty"`
	// Indexes are reserved API; Job applies name/engine only today.
	// +optional
	Indexes []SpaceIndexSpec `json:"indexes,omitempty"`
	// Grants are reserved API; not applied by the Job yet.
	// +optional
	Grants []SpaceGrantSpec `json:"grants,omitempty"`
}

type SpaceIndexSpec struct {
	Name   string   `json:"name"`
	Type   string   `json:"type,omitempty"` // TREE|HASH|RTREE|BITSET
	Unique *bool    `json:"unique,omitempty"`
	Parts  []string `json:"parts,omitempty"`
}

type SpaceGrantSpec struct {
	User       string   `json:"user,omitempty"`
	Privileges []string `json:"privileges,omitempty"`
}

// ExternalReplicationSpec configures optional external replicas.
type ExternalReplicationSpec struct {
	Enabled bool `json:"enabled,omitempty"`
	// Mode is async|sync (sync may be rejected when unsupported for the topology).
	Mode string `json:"mode,omitempty"`
	// Strategy selects how peers are applied: declareOnly|peerInShard|sideGroup|applyJob.
	// Empty defaults to declareOnly (status-only, manual).
	Strategy string `json:"strategy,omitempty"`
	// Endpoints are remote URIs (user@host:port) for sideGroup|applyJob|declareOnly.
	Endpoints []string `json:"endpoints,omitempty"`
	// Shards maps remote peers into storage replicasets (peerInShard).
	Shards []ExternalReplicationShard `json:"shards,omitempty"`
}

// ExternalReplicationShard attaches remote instances to one storage shard index.
type ExternalReplicationShard struct {
	Shard int `json:"shard"`
	// Endpoints are remote peers for this shard (name optional → auto-generated).
	Endpoints []ExternalReplicationEndpoint `json:"endpoints,omitempty"`
}

// ExternalReplicationEndpoint is one remote instance URI.
type ExternalReplicationEndpoint struct {
	// Name is the Tarantool instance name in config.yml (optional).
	Name string `json:"name,omitempty"`
	// URI is host:port or user@host:port (password via existing credentials / URI user only).
	URI string `json:"uri,omitempty"`
}

// IsReconciliationDisabled reports pause via AnnotationReconciliationLoop=disabled.
func IsReconciliationDisabled(obj metav1.Object) bool {
	if obj == nil || obj.GetAnnotations() == nil {
		return false
	}
	return platform.ReconciliationPaused(obj.GetAnnotations())
}

// ExtReplStrategyResolved returns strategy or declareOnly default.
func ExtReplStrategyResolved(spec *ExternalReplicationSpec) string {
	if spec == nil || strings.TrimSpace(spec.Strategy) == "" {
		return ExtReplStrategyDeclareOnly
	}
	return strings.TrimSpace(spec.Strategy)
}

// ExtReplHasPeers reports whether any peer URI is configured.
func ExtReplHasPeers(spec *ExternalReplicationSpec) bool {
	if spec == nil {
		return false
	}
	if len(spec.Endpoints) > 0 {
		return true
	}
	for _, sh := range spec.Shards {
		for _, ep := range sh.Endpoints {
			if strings.TrimSpace(ep.URI) != "" {
				return true
			}
		}
	}
	return false
}
