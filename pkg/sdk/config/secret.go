package config

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/tt"
)

// ResolveClientPassword loads the password from PlatformSpec credentials secret ref.
func ResolveClientPassword(ctx context.Context, c client.Client, h *cluster.Handle) (string, error) {
	ref := tt.ClientPasswordSecretRef(h.Plat.Credentials)
	if ref == nil || ref.Name == "" {
		return "", fmt.Errorf("tarantool.credentials.clientUser.passwordSecretRef is required")
	}
	return resolveSecretKey(ctx, c, h.Namespace(), ref)
}

func resolveSecretKey(ctx context.Context, c client.Client, namespace string, ref *corev1.SecretKeySelector) (string, error) {
	key := ref.Key
	if key == "" {
		key = defaultPasswordSecretKey
	}
	sec := &corev1.Secret{}
	if err := c.Get(ctx, types.NamespacedName{Namespace: namespace, Name: ref.Name}, sec); err != nil {
		return "", fmt.Errorf("passwordSecretRef %q: %w", ref.Name, err)
	}
	raw, ok := sec.Data[key]
	if !ok || len(raw) == 0 {
		return "", fmt.Errorf("passwordSecretRef %q missing key %q", ref.Name, key)
	}
	return string(raw), nil
}
