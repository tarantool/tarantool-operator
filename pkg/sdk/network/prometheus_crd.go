package network

import (
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

// prometheusCRDUnavailable reports Prometheus Operator CRDs are not registered in the cluster.
func prometheusCRDUnavailable(err error) bool {
	if err == nil {
		return false
	}
	if apierrors.IsNotFound(err) {
		return true
	}
	return strings.Contains(err.Error(), "no matches for kind")
}
