package objectutil

import (
	"fmt"

	"sigs.k8s.io/controller-runtime/pkg/client"
)

// DeepCopy returns a deep copy of obj as client.Object.
func DeepCopy(obj client.Object) (client.Object, error) {
	copied, ok := obj.DeepCopyObject().(client.Object)
	if !ok {
		return nil, fmt.Errorf("deep copy is not a client.Object")
	}
	return copied, nil
}
