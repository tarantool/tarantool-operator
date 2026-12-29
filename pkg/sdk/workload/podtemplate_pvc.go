package workload

import (
	corev1 "k8s.io/api/core/v1"

	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
)

const (
	pvcNameData = "data"
	pvcNameWal  = "wal"
)

// PersistenceFromPodTemplate reads PVC sizing from podTemplate.volumeClaimTemplates.
// Typed persistence from the product layer wins when set.
func PersistenceFromPodTemplate(pt *commonv1.PodTemplateSpec, current ReplicasetPersistence) ReplicasetPersistence {
	if pt == nil || len(pt.VolumeClaimTemplates) == 0 {
		return current
	}
	out := current
	for i := range pt.VolumeClaimTemplates {
		tpl := &pt.VolumeClaimTemplates[i]
		size := storageRequest(tpl)
		sc := storageClassName(tpl)
		switch tpl.Name {
		case pvcNameData, "":
			if out.DataSize == "" && size != "" {
				out.DataSize = size
			}
			if out.DataStorageClass == "" && sc != "" {
				out.DataStorageClass = sc
			}
		case pvcNameWal:
			out.WalEnabled = true
			if out.WalSize == "" && size != "" {
				out.WalSize = size
			}
			if out.WalStorageClass == "" && sc != "" {
				out.WalStorageClass = sc
			}
		}
	}
	return out
}

func storageRequest(pvc *corev1.PersistentVolumeClaim) string {
	if pvc == nil {
		return ""
	}
	qty := pvc.Spec.Resources.Requests[corev1.ResourceStorage]
	return qty.String()
}

func storageClassName(pvc *corev1.PersistentVolumeClaim) string {
	if pvc == nil || pvc.Spec.StorageClassName == nil {
		return ""
	}
	return *pvc.Spec.StorageClassName
}
