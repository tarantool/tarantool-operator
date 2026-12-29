package recovery

import (
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Reconciler owns pod bounce and PVC-replace recovery steps.
type Reconciler struct {
	Client client.Client
	Scheme *runtime.Scheme
}
