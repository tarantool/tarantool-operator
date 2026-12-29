// Package platform holds CE-neutral Kubernetes label and annotation keys for the
// Tarantool operator platform layer. Product operators only inject
// app.kubernetes.io/name and instance; they must not define platform key strings.
package platform

// Domain is the annotation/label prefix for all operator-managed platform metadata.
const Domain = "tarantool.example.org"

// RestoreInProgress reports whether a restore holds the storage pods of a cluster.
// The restore deletes them and its Jobs mount their volumes, so the replicaset
// controller must not recreate them until the annotation is removed.
func RestoreInProgress(annotations map[string]string) bool {
	return annotations[AnnRestoreInProgress] != ""
}

// AnnReconciliationLoop with the value ReconciliationDisabled pauses reconciliation of a cluster.
// It is the break-glass switch for manual work. Deleting the cluster still works.
const (
	AnnReconciliationLoop  = Domain + "/reconciliationLoop"
	ReconciliationDisabled = "disabled"
)

// ReconciliationPaused reports whether the annotations ask for a paused cluster.
func ReconciliationPaused(annotations map[string]string) bool {
	return annotations[AnnReconciliationLoop] == ReconciliationDisabled
}

// FinalizerDrainBuckets delays TtReplicaset deletion until vshard buckets are drained (RFC §4.2).
const FinalizerDrainBuckets = "tarantool.io/drain-buckets"

// Platform workload label keys (fixed domain).
const (
	LabelRole        = Domain + "/role"
	LabelShard       = Domain + "/shard"
	LabelReplica     = Domain + "/replica"
	LabelVShardRole  = Domain + "/vshard-role"
	LabelGroup       = Domain + "/group"
	LabelClusterName = Domain + "/cluster-name"
)

// Platform annotation keys (operator-managed).
const (
	AnnAllowScaleDown          = Domain + "/allow-scale-down"
	AnnBootstrapDone           = Domain + "/bootstrap-fingerprint"
	AnnConfigFingerprint       = Domain + "/config-fingerprint"
	AnnConfigRestart           = Domain + "/config-restart"
	AnnDiscoverGeneration      = Domain + "/discover-generation"
	AnnDraining                = Domain + "/draining"
	AnnInstanceWorkloadsFP     = Domain + "/instance-workloads-fp"
	AnnJobsImage               = Domain + "/jobs-image"
	AnnJobsServiceAccount      = Domain + "/jobs-serviceaccount"
	AnnManagedAdditional       = Domain + "/managed-additional"
	AnnObservedRole            = Domain + "/observed-role"
	AnnPartOf                  = Domain + "/part-of"
	AnnPodBounceAt             = Domain + "/pod-bounce-at"
	AnnPodExtrasFP             = Domain + "/pod-extras-fp"
	AnnPVCReplace              = Domain + "/pvc-replace"
	AnnPVCUnusable             = Domain + "/pvc-unusable"
	AnnRebalancePhase          = Domain + "/rebalance-phase"
	AnnRestoreCredsFingerprint = Domain + "/restore-creds-fingerprint"
	AnnRestoreFingerprint      = Domain + "/restore-fingerprint"
	AnnRestoreRetry            = Domain + "/restore-retry"
	AnnRestoreInProgress       = Domain + "/restore-in-progress"
	AnnTopologyApplied         = Domain + "/topology-fingerprint-applied"
	AnnTrustBundle             = Domain + "/trust-bundle"
	AnnSchemaUpgradeFP         = Domain + "/schema-upgrade-fingerprint"
	AnnMetricsService          = Domain + "/metrics-service"
	AnnServiceMonitor          = Domain + "/service-monitor"
	AnnPrometheusRule          = Domain + "/prometheus-rule"
	AnnPrimaryUpdateMethod     = Domain + "/primary-update-method"
	AnnPVCRetention            = Domain + "/pvc-retention"
	AnnScaleDownPolicy         = Domain + "/scale-down-policy"
	AnnPodRecovery             = Domain + "/pod-recovery"
	AnnJob                     = Domain + "/job"
)

// IsOperatorManaged reports whether key is owned by the platform operator.
func IsOperatorManaged(key string) bool {
	return len(key) > len(Domain) && key[:len(Domain)] == Domain && key[len(Domain)] == '/'
}

// Scheme selects Kubernetes recommended labels for a product chart.
type Scheme struct {
	AppNameKey  string
	AppNameVal  string
	InstanceKey string
}

func DefaultScheme() Scheme {
	return Scheme{
		AppNameKey:  "app.kubernetes.io/name",
		AppNameVal:  "tarantool",
		InstanceKey: "app.kubernetes.io/instance",
	}
}

func (s Scheme) WithAppName(val string) Scheme {
	if val != "" {
		s.AppNameVal = val
	}
	return s
}

func (Scheme) RoleKey() string { return LabelRole }

func (Scheme) ShardKey() string { return LabelShard }

func (Scheme) ReplicaKey() string { return LabelReplica }

func (Scheme) GroupKey() string { return LabelGroup }

func (Scheme) ClusterNameKey() string { return LabelClusterName }
