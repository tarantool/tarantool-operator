package workload

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
)

func TestPersistenceFromPodTemplate(t *testing.T) {
	t.Parallel()
	sc := "fast"
	pt := &commonv1.PodTemplateSpec{
		VolumeClaimTemplates: []corev1.PersistentVolumeClaim{{
			ObjectMeta: metav1.ObjectMeta{Name: "data"},
			Spec: corev1.PersistentVolumeClaimSpec{
				StorageClassName: &sc,
				Resources: corev1.VolumeResourceRequirements{
					Requests: corev1.ResourceList{
						corev1.ResourceStorage: resource.MustParse("10Gi"),
					},
				},
			},
		}, {
			ObjectMeta: metav1.ObjectMeta{Name: "wal"},
			Spec: corev1.PersistentVolumeClaimSpec{
				Resources: corev1.VolumeResourceRequirements{
					Requests: corev1.ResourceList{
						corev1.ResourceStorage: resource.MustParse("2Gi"),
					},
				},
			},
		}},
	}
	got := PersistenceFromPodTemplate(pt, ReplicasetPersistence{})
	if got.DataSize != "10Gi" || got.DataStorageClass != "fast" {
		t.Fatalf("data: %+v", got)
	}
	if !got.WalEnabled || got.WalSize != "2Gi" {
		t.Fatalf("wal: %+v", got)
	}

	fallback := ReplicasetPersistence{DataSize: "5Gi"}
	got = PersistenceFromPodTemplate(pt, fallback)
	if got.DataSize != "5Gi" {
		t.Fatalf("fallback wins: %+v", got)
	}
}
