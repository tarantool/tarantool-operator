package status_test

import (
	"testing"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"tarantool-operator/pkg/sdk/status"
)

func TestSetCondition(t *testing.T) {
	t.Parallel()
	var conds []metav1.Condition
	status.SetCondition(&conds, "Ready", metav1.ConditionTrue, "Ok", "ready")
	if !meta.IsStatusConditionTrue(conds, "Ready") {
		t.Fatal("Ready")
	}
	status.SetCondition(&conds, "Ready", metav1.ConditionFalse, "Wait", "not yet")
	c := meta.FindStatusCondition(conds, "Ready")
	if c == nil || c.Reason != "Wait" {
		t.Fatalf("%+v", c)
	}
}

func TestSetCondition_addsSecondType(t *testing.T) {
	t.Parallel()
	var conds []metav1.Condition
	status.SetCondition(&conds, "Ready", metav1.ConditionTrue, "Ok", "ready")
	status.SetCondition(&conds, "Progressing", metav1.ConditionTrue, "Work", "busy")
	if len(conds) != 2 {
		t.Fatalf("len=%d", len(conds))
	}
	if meta.FindStatusCondition(conds, "Progressing") == nil {
		t.Fatal("Progressing missing")
	}
}
