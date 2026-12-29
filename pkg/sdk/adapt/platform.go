package adapt

import (
	"strings"

	corev1 "k8s.io/api/core/v1"

	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

// ApplyTLS copies TLS settings from a product CR into platform spec.
func ApplyTLS(plat *sdktypes.PlatformSpec, tls *commonv1.TLSSpec) {
	if plat == nil || tls == nil {
		return
	}
	if tls.Enabled != nil {
		plat.TLS.Enabled = *tls.Enabled
	}
	plat.TLS.ExistingSecret = tls.ExistingSecret
	plat.TLS.MountPath = tls.MountPath
}

// ApplyTrustBundle wires a BYO CA bundle Secret for auto-reload.
func ApplyTrustBundle(plat *sdktypes.PlatformSpec, trust *corev1.LocalObjectReference) {
	if plat == nil || trust == nil {
		return
	}
	if name := strings.TrimSpace(trust.Name); name != "" {
		plat.TrustBundle.ExistingSecret = name
		plat.TrustBundle.AutoReload = true
	}
}

// ApplyProductAnnotations copies workload/lifecycle knobs from product CR annotations.
func ApplyProductAnnotations(plat *sdktypes.PlatformSpec, ann map[string]string) {
	if plat == nil || len(ann) == 0 {
		return
	}
	sdktypes.ApplyLifecycleAnnotations(plat, ann)
}
