package v1alpha1_test

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
)

func TestIsReconciliationDisabled(t *testing.T) {
	t.Parallel()
	if tarantoolv1alpha1.IsReconciliationDisabled(nil) {
		t.Fatal("nil should be enabled")
	}
	obj := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "demo"}}
	if tarantoolv1alpha1.IsReconciliationDisabled(obj) {
		t.Fatal("no annotations should be enabled")
	}
	obj.Annotations = map[string]string{}
	if tarantoolv1alpha1.IsReconciliationDisabled(obj) {
		t.Fatal("empty annotations should be enabled")
	}
	obj.Annotations[tarantoolv1alpha1.AnnotationReconciliationLoop] = "enabled"
	if tarantoolv1alpha1.IsReconciliationDisabled(obj) {
		t.Fatal("non-disabled value should be enabled")
	}
	obj.Annotations[tarantoolv1alpha1.AnnotationReconciliationLoop] = tarantoolv1alpha1.ReconciliationDisabled
	if !tarantoolv1alpha1.IsReconciliationDisabled(obj) {
		t.Fatal("expected disabled")
	}
}
