package adapt

import (
	"strings"

	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
	"tarantool-operator/operators/tarantool/hooks"
	"tarantool-operator/operators/tarantool/product"
	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	sdkadapt "tarantool-operator/pkg/sdk/adapt"
	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
	"tarantool-operator/pkg/sdk/cluster"
	sdkcredentials "tarantool-operator/pkg/sdk/credentials"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

const (
	// AnnotationProduct marks TtCluster as TDB-managed for aggregate/pipeline.
	AnnotationProduct = "tarantool.example.org/product"
	ProductTarantool  = "tarantool"
)

// MultiCRInput is the CR graph for one logical cluster (RFC product + platform layers).
type MultiCRInput struct {
	Cluster     *ttv2alpha1.TtCluster
	Product     *tarantoolv1alpha1.TarantoolCluster
	Storages    []*tarantoolv1alpha1.TarantoolStorage
	Routers     []*tarantoolv1alpha1.TarantoolRouters
	Replicasets []ttv2alpha1.TtReplicaset
}

// AggregateMultiCR maps multi-CR graph into a single SDK Handle (TtCluster is Object).
func AggregateMultiCR(in MultiCRInput) *cluster.Handle {
	if in.Cluster == nil {
		return nil
	}
	cfg := configDesireFromMultiCR(in)
	plat := platformSpecFromMultiCR(in)
	return &cluster.Handle{
		Object:    in.Cluster,
		Plat:      plat,
		Config:    cfg,
		Ops:       opsDesireFromMultiCR(in),
		Hooks:     Hooks(cfg),
		Labels:    LabelScheme(),
		Mutator:   sdktypes.NopMutator{},
		Augmenter: hooks.NewExtReplAugmenterFromProduct(in.Product),
		Product:   product.Extensions{},
	}
}

func platformSpecFromMultiCR(in MultiCRInput) sdktypes.PlatformSpec {
	topo := sdkadapt.TopologyFromNativeConfig(productNativeConfig(in.Product), sdkadapt.DefaultTopologyHA())
	plat := sdkadapt.PlatformFromTopology(topo, nil)
	if in.Product == nil {
		return plat
	}
	clusterName := ""
	if in.Cluster != nil {
		clusterName = in.Cluster.Name
	}
	inPlat := sdkadapt.ProductPlatformInput{
		ClusterName:   clusterName,
		Image:         in.Product.Spec.Image,
		JobsImage:     in.Product.Spec.JobsImage,
		ConfigStorage: in.Product.Spec.ConfigStorage,
		TLS:           in.Product.Spec.TLS,
		TrustBundle:   in.Product.Spec.TrustBundle,
		CredSecret:    in.Product.Spec.CredentialsSecret,
		Annotations:   in.Product.Annotations,
	}
	if in.Product.Spec.Credentials != nil {
		if u := in.Product.Spec.Credentials.ClientUser; u != nil && strings.TrimSpace(u.Name) != "" {
			inPlat.ClientUser = strings.TrimSpace(u.Name)
		}
		if eu := sdkcredentials.ExtraUsersFromSpec(in.Product.Spec.Credentials.Users); len(eu) > 0 {
			inPlat.ExtraUsers = eu
		}
	}
	sdkadapt.ApplyProductPlatform(&plat, inPlat)
	mapManagedServices(&plat, in)
	return plat
}

func productNativeConfig(tdbCluster *tarantoolv1alpha1.TarantoolCluster) *commonv1.NativeConfig {
	if tdbCluster == nil {
		return nil
	}
	return tdbCluster.Spec.Config
}

func opsDesireFromMultiCR(in MultiCRInput) sdktypes.OpsDesire {
	var ops sdktypes.OpsDesire
	if in.Product == nil || in.Product.Spec.Backup == nil {
		return ops
	}
	b := in.Product.Spec.Backup
	ops.Backup = sdkadapt.ScheduledBackupSpec(sdkadapt.ScheduledBackupInput{
		Enabled:     b.Enabled,
		Schedule:    b.Schedule,
		Destination: b.Destination,
		S3SecretRef: b.S3SecretRef,
		Retention:   b.Retention,
	})
	return ops
}

func configDesireFromMultiCR(in MultiCRInput) sdktypes.ConfigDesire {
	groups := make([]sdkadapt.NamedNativeConfig, 0, len(in.Storages))
	for _, s := range in.Storages {
		if s != nil {
			groups = append(groups, sdkadapt.NamedNativeConfig{Name: s.Name, Config: s.Spec.Config})
		}
	}
	var cs tarantoolv1alpha1.TarantoolClusterSpec
	if in.Product != nil {
		cs = in.Product.Spec
	}
	return sdkadapt.BuildConfigDesire(sdkadapt.ConfigDesireInput{
		BootstrapEnabled: true,
		Cluster:          in.Cluster,
		ProductConfig:    cs.Config,
		Groups:           groups,
		Replicasets:      in.Replicasets,
		ConfigStorage:    cs.ConfigStorage,
	})
}
