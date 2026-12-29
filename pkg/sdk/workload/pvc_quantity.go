package workload

import (
	"fmt"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

func parsePVCStorageQuantity(size string) (resource.Quantity, error) {
	qty, err := resource.ParseQuantity(size)
	if err != nil {
		return resource.Quantity{}, fmt.Errorf("parse size %q: %w", size, err)
	}
	return qty, nil
}

func pvcSpecForSize(size, storageClass string) (corev1.PersistentVolumeClaimSpec, error) {
	qty, err := parsePVCStorageQuantity(size)
	if err != nil {
		return corev1.PersistentVolumeClaimSpec{}, err
	}
	spec := corev1.PersistentVolumeClaimSpec{
		AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
		Resources: corev1.VolumeResourceRequirements{
			Requests: corev1.ResourceList{corev1.ResourceStorage: qty},
		},
	}
	if storageClass != "" {
		sc := storageClass
		spec.StorageClassName = &sc
	}
	return spec, nil
}
