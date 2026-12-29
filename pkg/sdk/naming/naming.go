// Package naming provides stable resource name helpers without product Kind imports.
package naming

import (
	"strconv"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	CredentialsSecretSuffix    = "-tarantool-credentials" //nolint:gosec // a Secret name suffix, not a credential
	TLSCertificateSecretSuffix = "-tls-certificate"
)

// ClusterInstance resolves the helm/k8s instance name from labels or object name.
func ClusterInstance(obj metav1.Object, instanceLabelKey, partOfLabelKey string) string {
	if obj == nil {
		return ""
	}
	labels := obj.GetLabels()
	if labels != nil {
		if v := labels[instanceLabelKey]; v != "" {
			return v
		}
		if partOfLabelKey != "" {
			if v := labels[partOfLabelKey]; v != "" {
				return v
			}
		}
	}
	return obj.GetName()
}

// CredentialsSecretName is {instance}-tarantool-credentials.
func CredentialsSecretName(instance string) string {
	return instance + CredentialsSecretSuffix
}

// TLSCertificateSecretName is {instance}-tls-certificate.
func TLSCertificateSecretName(instance string) string {
	return instance + TLSCertificateSecretSuffix
}

// AtoiLabel parses a decimal label; invalid/empty defaults to 0.
func AtoiLabel(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}
