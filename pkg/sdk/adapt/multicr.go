package adapt

import (
	"strings"

	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
)

// ResolveAppImage formats repository:tag from a product image spec.
func ResolveAppImage(img commonv1.ImageSpec) string {
	out := strings.TrimSpace(img.Repository)
	if out == "" {
		return ""
	}
	if tag := strings.TrimSpace(img.Tag); tag != "" {
		return out + ":" + tag
	}
	return out
}
