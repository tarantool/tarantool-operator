// Package types holds Tarantool Operator SDK runtime contracts.
// Product operators map their CR Spec into these types and pass them to the pipeline.
// This package must not import product API kinds.
//
// PlatformSpec is intentionally a *core* (workloads/network/recovery), not a product bag.
// Config and ops knobs live on cluster.Handle as ConfigDesire / OpsDesire.
// Product-private data goes on Handle.Product (SDK never type-asserts it).
package types

import (
	"context"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"tarantool-operator/pkg/sdk/platform"
)

// ClusterObject is any product custom resource the pipeline reconciles.
type ClusterObject = client.Object

const (
	GroupRouters  = "routers"
	GroupStorages = "storages"
	RoleStorage   = "storage"
	RoleRouter    = "router"
)

// VshardShardingRoles returns default vshard roles for storages/routers groups.
func VshardShardingRoles(group string) []string {
	switch group {
	case GroupRouters:
		return []string{"router"}
	case GroupStorages:
		return []string{"storage"}
	default:
		return nil
	}
}

type FailoverMode string

const (
	FailoverElection   FailoverMode = "election"
	FailoverManual     FailoverMode = "manual"
	FailoverSupervised FailoverMode = "supervised"
)

// LabelScheme selects Kubernetes recommended labels for a product (app name / instance).
// Platform label/annotation keys are fixed in pkg/sdk/platform (tarantool.example.org).
type LabelScheme = platform.Scheme

type CredentialUser struct {
	Name               string
	Roles              []string
	Privileges         []CredentialPrivilege
	PasswordContextKey string
	PasswordEnv        string
	PasswordSecretName string
	PasswordSecretKey  string
}

type CredentialPrivilege struct {
	Permissions []string
	Universe    *bool
	Spaces      []string
}

type ImagesSpec struct {
	App             string
	AppRepository   string
	AppTag          string
	ImageRegistry   string
	Jobs            string
	InstanceManager string
}

type TopologySpec struct {
	StorageShards   int
	StorageReplicas int
	RouterEnabled   bool
	RouterShards    int
	RouterReplicas  int
}

type PersistenceSpec struct {
	Size             string
	StorageClassName string
	WALEnabled       bool
	WALSize          string
	WALStorageClass  string
}

type PlacementSpec struct {
	NodeSelector map[string]string
	Tolerations  []corev1.Toleration
	Affinity     *corev1.Affinity
	PerRole      map[string]PlacementSpec
}

type ResourcesSpec struct {
	Storage corev1.ResourceRequirements
	Router  corev1.ResourceRequirements
}

// RolePodSpec is workload pod shape for a role (not config.yml group roles).
type RolePodSpec struct {
	Resources           corev1.ResourceRequirements
	TemplateLabels      map[string]string
	TemplateAnnotations map[string]string
	Placement           PlacementSpec
	PodExtras           PodExtras
}

// PodExtras is extra init/sidecar/volume/env on a role pod (Spec → adapt).
type PodExtras struct {
	InitContainers []corev1.Container
	Containers     []corev1.Container
	Volumes        []corev1.Volume
	VolumeMounts   []corev1.VolumeMount
	Env            []corev1.EnvVar
}

type TLSSpec struct {
	Enabled        bool
	ExistingSecret string
	MountPath      string
}

type BackupSpec struct {
	Enabled     bool
	Schedule    string
	Destination string
	S3SecretRef string
	Retention   int32
}

// RestoreSpec is create-from-restore / one-shot restore intent (product Spec → adapt).
type RestoreSpec struct {
	Enabled     bool
	Destination string
	S3SecretRef string
	Archive     string
	Kind        string
	IncludeWal  *bool
}

type CredentialsRuntime struct {
	ClientUser       string
	ClientSecretName string
	ClientSecretKey  string
	AdminSecretName  string
	AdminSecretKey   string
	ExtraUsers       []CredentialUser
}

type ManagedServiceSpec struct {
	Enabled     bool
	Type        string
	Annotations map[string]string
}

// ServiceMonitorSpec configures a Prometheus Operator ServiceMonitor for router metrics.
type ServiceMonitorSpec struct {
	Enabled     bool
	Interval    string
	ScrapePath  string
	Scheme      string
	Labels      map[string]string
	Annotations map[string]string
}

// PrometheusRuleSpec configures a Prometheus Operator PrometheusRule for cluster alerts.
type PrometheusRuleSpec struct {
	Enabled     bool
	Labels      map[string]string
	Annotations map[string]string
}

type AdditionalServiceSpec struct {
	Name         string
	Type         string
	SelectorType string
	Annotations  map[string]string
}

type ManagedServicesSpec struct {
	Router          ManagedServiceSpec
	Metrics         ManagedServiceSpec
	ServiceMonitor  ServiceMonitorSpec
	PrometheusRule  PrometheusRuleSpec
	RouterHeadless  ManagedServiceSpec
	StorageHeadless ManagedServiceSpec
	Additional      []AdditionalServiceSpec
}

type TrustBundleSpec struct {
	ExistingSecret string
	AutoReload     bool
}

// PlatformSpec is the *core* desired platform state shared by all products:
// topology, images, persistence, router/storage pods, network, recovery policies.
// It must stay free of product-only and ops-only bags — those live on Handle.Config / Handle.Ops / Handle.Product.
type PlatformSpec struct {
	Topology            TopologySpec
	Images              ImagesSpec
	Persistence         PersistenceSpec
	RouterEnabled       bool
	Router              RolePodSpec
	Storage             RolePodSpec
	TLS                 TLSSpec
	Placement           PlacementSpec // global
	Resources           ResourcesSpec
	Credentials         CredentialsRuntime
	ManagedServices     ManagedServicesSpec
	TrustBundle         TrustBundleSpec
	PodRecoveryEnabled  bool
	ScaleDownPolicy     string
	PVCRetention        string
	PrimaryUpdateMethod string
}

// ConfigHierarchy is tier-2/3 user config overrides (go-config inheritance zones).
type ConfigHierarchy struct {
	Global      map[string]any
	Groups      map[string]any
	Replicasets map[string]any
	Instances   map[string]any
	Document    map[string]any // tier-3 expert fragment
}

// ConfigDesire is centralized config.yml / publish / bootstrap knobs.
// Products map CR → ConfigDesire in adapt; ProductHooks supply product-only collectors.
type ConfigDesire struct {
	Failover          FailoverMode
	BootstrapStrategy string
	BootstrapEnabled  bool
	Hierarchy         ConfigHierarchy
	// Publish selects config delivery target (TtCluster / TarantoolCluster).
	Publish PublishTarget
}

// PublishTarget describes where the operator publishes full config YAML.
// Only the file mode exists. The config lands in a Secret named FileSecretName.
type PublishTarget struct {
	Mode           string
	FileSecretName string
}

// OpsDesire is optional backup/restore intent. Zero value = feature off.
type OpsDesire struct {
	Backup  BackupSpec
	Restore RestoreSpec
}

type ProductHooks interface {
	RolesCfg() map[string]any
	ExtraUsers() []CredentialUser
	ShardingRoles(group string) []string
	BootstrapEnabled() bool
	// ProductConfigDefaults returns operator-owned product knobs merged after the computed collectors.
	ProductConfigDefaults() map[string]any
	ConfigFingerprintExtra() string
}

type PodMutator interface {
	MutateAppContainer(c *corev1.Container, role, podName string) error
	ExtraPodSpec(role, podName string) (vols []corev1.Volume, mounts []corev1.VolumeMount, sidecars []corev1.Container, err error)
	ExtraEnv(role, podName string) []corev1.EnvVar
}

type ObjectRef struct {
	Kind string
	Name string
}

type StatusSink interface {
	SetProgressing(reason, msg string, ready, desired int32) error
	SetFailed(reason, msg string, refs ...ObjectRef) error
	SetReady(msg string, ready, desired int32) error
	Annotate(key, value string) error
}

type AddonReconciler interface {
	ReconcileAddons(ctx context.Context, obj ClusterObject, plat PlatformSpec) (ctrl.Result, error)
}

type NetworkAdapter interface {
	AnnotateService(svc *corev1.Service, role string) error
}

type CredentialsProvider interface {
	Ensure(ctx context.Context, obj ClusterObject, plat PlatformSpec) error
}

// ConfigAugmenter lets products inject Kind-specific config (e.g. externalReplication).
type ConfigAugmenter interface {
	AugmentConfig(doc map[string]any) error
	// FingerprintExtra contributes to config-publish / bootstrap gates (empty = none).
	FingerprintExtra() string
}

type NopMutator struct{}

func (NopMutator) MutateAppContainer(*corev1.Container, string, string) error { return nil }
func (NopMutator) ExtraPodSpec(string, string) ([]corev1.Volume, []corev1.VolumeMount, []corev1.Container, error) {
	return nil, nil, nil, nil
}
func (NopMutator) ExtraEnv(string, string) []corev1.EnvVar { return nil }

// NopAugmenter is a no-op ConfigAugmenter for vanilla / test handles.
type NopAugmenter struct{}

func (NopAugmenter) AugmentConfig(map[string]any) error { return nil }
func (NopAugmenter) FingerprintExtra() string           { return "" }

var _ ConfigAugmenter = NopAugmenter{}

type PipelineOptions struct {
	Scheme      *runtime.Scheme
	Client      client.Client
	Labels      LabelScheme
	Hooks       ProductHooks
	Mutator     PodMutator
	Sink        StatusSink
	Addons      AddonReconciler
	Network     NetworkAdapter
	Credentials CredentialsProvider
	Augmenter   ConfigAugmenter
	JobsImage   string
	// Workloads is optional; when set, pipeline runs ReconcileAll on Handle before addons.
	// Typed as any to avoid import cycle with workload package; callers pass workload.Ensurer.
	Workloads any
	// DisableUpgrade skips rolling image replacement in post-config phase.
	DisableUpgrade bool
	// DisableRebalance skips vshard rebalance Jobs in post-config phase.
	DisableRebalance bool
}
