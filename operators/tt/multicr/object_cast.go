package multicr

import "sigs.k8s.io/controller-runtime/pkg/client"

// ObjectAs type-asserts obj to T with a comma-ok check (satisfies errcheck/glint type-assertion).
func ObjectAs[T client.Object](obj client.Object) (T, bool) {
	v, ok := obj.(T)
	return v, ok
}
