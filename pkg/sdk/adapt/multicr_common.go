package adapt

import (
	"strings"

	corev1 "k8s.io/api/core/v1"

	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
	"tarantool-operator/pkg/sdk/config"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

// DefaultTopologyHA is the fallback when spec.config has no topology overlay.
func DefaultTopologyHA() sdktypes.TopologySpec {
	return sdktypes.TopologySpec{
		StorageShards:   1,
		StorageReplicas: 1,
		RouterEnabled:   true,
		RouterShards:    1,
		RouterReplicas:  1,
	}
}

// TopologyFromNativeConfig parses product spec.config groups into TopologySpec.
func TopologyFromNativeConfig(native *commonv1.NativeConfig, defaultTopo sdktypes.TopologySpec) sdktypes.TopologySpec {
	if native == nil {
		return defaultTopo
	}
	hier, err := config.ParseNativeConfigHierarchy(config.NativeConfigRaw(native))
	if err != nil {
		return defaultTopo
	}
	if topo, ok := config.TopologySpecFromHierarchy(hier); ok {
		return topo
	}
	return defaultTopo
}

// ProductPlatformInput is the shared product CR → PlatformSpec projection (excl. topology extras).
type ProductPlatformInput struct {
	ClusterName   string
	Image         commonv1.ImageSpec
	JobsImage     string
	ConfigStorage commonv1.ConfigStorageSpec
	TLS           *commonv1.TLSSpec
	TrustBundle   *corev1.LocalObjectReference
	CredSecret    string
	ClientUser    string
	ExtraUsers    []sdktypes.CredentialUser
	Annotations   map[string]string
}

// ApplyProductPlatform maps common product fields into an existing PlatformSpec.
func ApplyProductPlatform(plat *sdktypes.PlatformSpec, in ProductPlatformInput) {
	if plat == nil {
		return
	}
	plat.Images.App = ResolveAppImage(in.Image)
	if jobs := strings.TrimSpace(in.JobsImage); jobs != "" {
		plat.Images.Jobs = jobs
	}
	ApplyTrustBundle(plat, in.TrustBundle)
	ApplyTLS(plat, in.TLS)
	if sec := strings.TrimSpace(in.CredSecret); sec != "" {
		plat.Credentials.ClientSecretName = sec
	}
	if u := strings.TrimSpace(in.ClientUser); u != "" {
		plat.Credentials.ClientUser = u
	}
	if len(in.ExtraUsers) > 0 {
		plat.Credentials.ExtraUsers = in.ExtraUsers
	}
	if len(in.Annotations) > 0 {
		ApplyProductAnnotations(plat, in.Annotations)
	}
}

// NamedNativeConfig is one group CR native config overlay.
type NamedNativeConfig struct {
	Name   string
	Config *commonv1.NativeConfig
}

// ConfigDesireInput builds ConfigDesire for multi-CR products.
type ConfigDesireInput struct {
	Failover          sdktypes.FailoverMode
	BootstrapStrategy string
	BootstrapEnabled  bool
	Cluster           *ttv2alpha1.TtCluster
	ProductConfig     *commonv1.NativeConfig
	Groups            []NamedNativeConfig
	Replicasets       []ttv2alpha1.TtReplicaset
	ConfigStorage     commonv1.ConfigStorageSpec
}

// BuildConfigDesire merges cluster/product/group/replicaset hierarchy and publish target.
func BuildConfigDesire(in ConfigDesireInput) sdktypes.ConfigDesire {
	failover := in.Failover
	if failover == "" {
		failover = sdktypes.FailoverElection
	}
	strategy := in.BootstrapStrategy
	if strategy == "" {
		strategy = "auto"
	}
	cfg := sdktypes.ConfigDesire{
		Failover:          failover,
		BootstrapStrategy: strategy,
		BootstrapEnabled:  in.BootstrapEnabled,
	}
	MergeClusterHierarchy(&cfg, clusterHierarchyInput(in.Cluster))
	MergeProductNativeConfig(&cfg, in.ProductConfig)
	for _, g := range in.Groups {
		if g.Name != "" {
			MergeGroupNativeConfig(&cfg, g.Name, g.Config)
		}
	}
	MergeReplicasetHierarchy(&cfg, replicasetHierarchyInputs(in.Replicasets))
	cfg.Publish = PublishTargetFromCluster(in.Cluster, in.ConfigStorage)
	return cfg
}

// PublishTargetFromCluster maps TtCluster delivery + product configStorage.
func PublishTargetFromCluster(ttCluster *ttv2alpha1.TtCluster, cs commonv1.ConfigStorageSpec) sdktypes.PublishTarget {
	clusterName := ""
	deliveryType := ""
	if ttCluster != nil {
		clusterName = ttCluster.Name
		deliveryType = ttCluster.Spec.ConfigDelivery.Type
	}
	return config.PublishTargetFromConfigStorage(clusterName, deliveryType, cs)
}

func clusterHierarchyInput(c *ttv2alpha1.TtCluster) ClusterHierarchyInput {
	if c == nil {
		return ClusterHierarchyInput{}
	}
	return ClusterHierarchyInput{
		Config: c.Spec.Config,
	}
}

func replicasetHierarchyInputs(rs []ttv2alpha1.TtReplicaset) []ReplicasetHierarchyInput {
	out := make([]ReplicasetHierarchyInput, len(rs))
	for i := range rs {
		out[i] = ReplicasetHierarchyInput{
			Name:            rs[i].Name,
			Config:          rs[i].Spec.Config,
			InstanceConfigs: rs[i].Spec.InstanceConfigs,
		}
	}
	return out
}

// PlatformFromTopology builds a PlatformSpec shell with RouterEnabled derived from topology.
func PlatformFromTopology(topo sdktypes.TopologySpec, routerEnabled *bool) sdktypes.PlatformSpec {
	enabled := topo.RouterShards > 0
	if routerEnabled != nil {
		enabled = *routerEnabled
	}
	return sdktypes.PlatformSpec{
		Topology:      topo,
		RouterEnabled: enabled,
		ManagedServices: sdktypes.ManagedServicesSpec{
			RouterHeadless:  sdktypes.ManagedServiceSpec{Enabled: true},
			StorageHeadless: sdktypes.ManagedServiceSpec{Enabled: true},
		},
	}
}
