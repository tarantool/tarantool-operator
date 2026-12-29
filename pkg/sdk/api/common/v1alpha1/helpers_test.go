package v1alpha1_test

import (
	"testing"

	corev1 "k8s.io/api/core/v1"

	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
)

func TestManagedServiceHelpers(t *testing.T) {
	t.Parallel()
	if !commonv1.ManagedServiceEnabled(nil, true) {
		t.Fatal("nil defaults true")
	}
	off := false
	if commonv1.ManagedServiceEnabled(&commonv1.ManagedServiceSpec{Enabled: &off}, true) {
		t.Fatal("explicit false")
	}
	if commonv1.ManagedServiceType(nil) != string(corev1.ServiceTypeClusterIP) {
		t.Fatal("default type")
	}
	if commonv1.ManagedServiceType(&commonv1.ManagedServiceSpec{Type: "NodePort"}) != "NodePort" {
		t.Fatal("custom type")
	}
}
