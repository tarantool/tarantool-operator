package platform

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// CopyConditions replaces dst with a deep copy of src conditions.
func CopyConditions(dst *[]metav1.Condition, src []metav1.Condition) {
	if dst == nil {
		return
	}
	out := make([]metav1.Condition, len(src))
	copy(out, src)
	*dst = out
}
