package network

import (
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Reconciler materializes managed and headless Services for a TarantoolDB.
type Reconciler struct {
	Client client.Client
	Scheme *runtime.Scheme
}
