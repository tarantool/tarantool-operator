package config

import (
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Reconciler materializes config ConfigMap/Secret and config-related Jobs.
type Reconciler struct {
	Client client.Client
	Scheme *runtime.Scheme
}
