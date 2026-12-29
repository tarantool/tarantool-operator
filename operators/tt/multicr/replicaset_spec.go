package multicr

import (
	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
)

// GroupReplicasetFields is the shared projection from a product group CR to TtReplicasetSpec.
type GroupReplicasetFields struct {
	ClusterName     string
	Group           string
	Replicas        int32
	Config          *commonv1.NativeConfig
	InstanceConfigs map[string]commonv1.NativeConfig
	PodTemplate     *commonv1.PodTemplateSpec
}

// NewGroupReplicasetFields is the single construction site for group → TtReplicaset projection fields.
func NewGroupReplicasetFields(
	clusterName, group string,
	replicas int32,
	config *commonv1.NativeConfig,
	instanceConfigs map[string]commonv1.NativeConfig,
	podTemplate *commonv1.PodTemplateSpec,
) GroupReplicasetFields {
	return GroupReplicasetFields{
		ClusterName:     clusterName,
		Group:           group,
		Replicas:        replicas,
		Config:          config,
		InstanceConfigs: instanceConfigs,
		PodTemplate:     podTemplate,
	}
}

// RouterReplicasetSpec builds a router group TtReplicasetSpec (one replica per replicaset).
func RouterReplicasetSpec(f GroupReplicasetFields) ttv2alpha1.TtReplicasetSpec {
	return ttv2alpha1.TtReplicasetSpec{
		ClusterName:     f.ClusterName,
		Group:           f.Group,
		Replicas:        1,
		Config:          f.Config,
		InstanceConfigs: f.InstanceConfigs,
		PodTemplate:     f.PodTemplate,
	}
}

// StorageReplicasetSpec builds a storage group TtReplicasetSpec with optional per-replicaset config overlay.
func StorageReplicasetSpec(f GroupReplicasetFields, rsName string, rsConfigs map[string]commonv1.NativeConfig) ttv2alpha1.TtReplicasetSpec {
	rsCfg := f.Config
	if frag, ok := rsConfigs[rsName]; ok {
		c := frag
		rsCfg = &c
	}
	return ttv2alpha1.TtReplicasetSpec{
		ClusterName:     f.ClusterName,
		Group:           f.Group,
		Replicas:        f.Replicas,
		Config:          rsCfg,
		InstanceConfigs: f.InstanceConfigs,
		PodTemplate:     f.PodTemplate,
	}
}
