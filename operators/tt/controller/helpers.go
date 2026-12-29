package controller

import (
	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
	"tarantool-operator/pkg/sdk/workload"
)

func ApplyReplicasetPodTemplate(rs *ttv2alpha1.TtReplicaset, persist workload.ReplicasetPersistence) workload.ReplicasetPersistence {
	return applyReplicasetPodTemplate(rs, persist)
}

func GroupPersistenceFromCommon(p *commonv1.GroupPersistenceSpec, pt *commonv1.PodTemplateSpec) workload.ReplicasetPersistence {
	return groupPersistenceFromCommon(p, pt)
}

func applyReplicasetPodTemplate(rs *ttv2alpha1.TtReplicaset, persist workload.ReplicasetPersistence) workload.ReplicasetPersistence {
	if rs != nil && rs.Spec.PodTemplate != nil {
		return workload.PersistenceFromPodTemplate(rs.Spec.PodTemplate, persist)
	}
	return persist
}

func groupPersistenceFromCommon(p *commonv1.GroupPersistenceSpec, pt *commonv1.PodTemplateSpec) workload.ReplicasetPersistence {
	empty := workload.ReplicasetPersistence{}
	if p == nil {
		if pt != nil {
			return workload.PersistenceFromPodTemplate(pt, empty)
		}
		return empty
	}
	if p.Data != nil {
		empty.DataSize = p.Data.Size
		empty.DataStorageClass = p.Data.StorageClassName
	}
	if p.Wal != nil {
		empty.WalEnabled = true
		empty.WalSize = p.Wal.Size
		empty.WalStorageClass = p.Wal.StorageClassName
		if empty.WalStorageClass == "" {
			empty.WalStorageClass = empty.DataStorageClass
		}
	}
	if pt != nil {
		empty = workload.PersistenceFromPodTemplate(pt, empty)
	}
	return empty
}
