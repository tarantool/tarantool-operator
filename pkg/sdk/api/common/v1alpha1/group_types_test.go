package v1alpha1_test

import (
	"testing"

	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
)

func TestStorageGroupSpec_ComposesSharedFields(t *testing.T) {
	spec := commonv1.StorageGroupSpec{
		ClusterRef:      commonv1.ClusterRef{ClusterName: "demo"},
		StorageTopology: commonv1.StorageTopology{Replicasets: 2, Replicas: 3},
	}
	if spec.ClusterName != "demo" || spec.Replicasets != 2 || spec.Replicas != 3 {
		t.Fatalf("spec=%+v", spec)
	}
}

func TestRoleGroupSpec_ComposesSharedFields(t *testing.T) {
	spec := commonv1.RoleGroupSpec{
		ClusterRef:   commonv1.ClusterRef{ClusterName: "demo"},
		RoleTopology: commonv1.RoleTopology{Replicas: 4},
	}
	if spec.Replicas != 4 {
		t.Fatalf("spec=%+v", spec)
	}
}
