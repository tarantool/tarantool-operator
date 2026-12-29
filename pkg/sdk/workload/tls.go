package workload

import (
	"context"
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/k8sbuild"
	sdknaming "tarantool-operator/pkg/sdk/naming"
	"tarantool-operator/pkg/sdk/workload/meta"
)

const (
	tlsVolumeName = "tarantool-tls"
)

var tlsMountPath = meta.TLSMountPath

// TLSCertificateSecretName is {instance}-tls-certificate (cert-manager issued).
func TLSCertificateSecretName(h *cluster.Handle) string {
	return sdknaming.TLSCertificateSecretName(h.Instance())
}

// ServerTLSSecretName prefers PlatformSpec TLS ExistingSecret (BYO), else managed name.
func ServerTLSSecretName(h *cluster.Handle) string {
	if byo := strings.TrimSpace(h.Plat.TLS.ExistingSecret); byo != "" {
		return byo
	}
	return TLSCertificateSecretName(h)
}

// AppendServerTLS mounts server TLS Secret when present.
func AppendServerTLS(
	ctx context.Context,
	c client.Client,
	h *cluster.Handle,
	vols []corev1.Volume,
	mounts []corev1.VolumeMount,
) ([]corev1.Volume, []corev1.VolumeMount, error) {
	// Enabled is the only switch. The config renderer turns TLS on from it, so
	// the pod must never mount a certificate that the config does not use, and
	// must never start without one that the config requires.
	if !h.Plat.TLS.Enabled {
		return vols, mounts, nil
	}
	name := ServerTLSSecretName(h)
	byo := strings.TrimSpace(h.Plat.TLS.ExistingSecret) != ""

	sec := &corev1.Secret{}
	err := c.Get(ctx, types.NamespacedName{Namespace: h.Namespace(), Name: name}, sec)
	if apierrors.IsNotFound(err) {
		if byo {
			return vols, mounts, fmt.Errorf("tls.existingSecret %q not found", name)
		}
		return vols, mounts, fmt.Errorf("tls is enabled but certificate secret %q not found; fix: create it or let cert-manager issue it", name)
	}
	if err != nil {
		return vols, mounts, err
	}
	if err := ensureTLSCAKey(ctx, c, sec); err != nil {
		return vols, mounts, err
	}

	mountPath := tlsMountPath
	if p := strings.TrimSpace(h.Plat.TLS.MountPath); p != "" {
		mountPath = p
	}

	vols = append(vols, corev1.Volume{
		Name: tlsVolumeName,
		VolumeSource: corev1.VolumeSource{
			Secret: &corev1.SecretVolumeSource{SecretName: name},
		},
	})
	mounts = append(mounts, k8sbuild.ReadOnlyMount(tlsVolumeName, mountPath))
	return vols, mounts, nil
}

func ensureTLSCAKey(ctx context.Context, c client.Client, sec *corev1.Secret) error {
	if sec.Data == nil {
		sec.Data = map[string][]byte{}
	}
	if len(sec.Data["ca.crt"]) > 0 {
		return nil
	}
	crt := sec.Data["tls.crt"]
	if len(crt) == 0 {
		return fmt.Errorf("tls secret %q/%q missing tls.crt", sec.Namespace, sec.Name)
	}
	patch := sec.DeepCopy()
	if patch.Data == nil {
		patch.Data = map[string][]byte{}
	}
	patch.Data["ca.crt"] = crt
	return c.Patch(ctx, patch, client.MergeFrom(sec))
}
