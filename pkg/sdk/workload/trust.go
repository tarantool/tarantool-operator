package workload

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"tarantool-operator/pkg/sdk/cluster"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"tarantool-operator/pkg/sdk/platform"
)

const (
	// TrustBundleSecretSuffix is the default CA bundle Secret name suffix.
	TrustBundleSecretSuffix = "-ca-certificate-bundle"
	trustBundleVolumeName   = "dp-ca-bundle"
	// Separate from server TLS mount (/etc/tarantool/tls).
	trustBundleMountPath = "/etc/pki/ca-trust/extracted/dp"
	trustBundleFileName  = "ca-bundle.crt"

	// AnnotationTrustBundle stores Secret name + content hash so pods reload when CA rotates.
	AnnotationTrustBundle = platform.AnnTrustBundle
	trustBundleAbsent     = "absent"
)

// TrustBundleSecretName is Spec.trustBundle.existingSecret, else {instance}-ca-certificate-bundle.
func TrustBundleSecretName(h *cluster.Handle) string {
	return cluster.TrustBundleSecretName(h)
}

// TrustBundleAutoReload follows PlatformSpec (adapt defaults to true).
func TrustBundleAutoReload(h *cluster.Handle) bool {
	return h.Plat.TrustBundle.AutoReload
}

// TrustBundleFingerprint is "{secretName}:{sha256[:16]}" of ca-bundle.crt, or "absent".
func TrustBundleFingerprint(ctx context.Context, c client.Client, h *cluster.Handle) (string, error) {
	name := TrustBundleSecretName(h)
	sec := &corev1.Secret{}
	err := c.Get(ctx, types.NamespacedName{Namespace: h.Namespace(), Name: name}, sec)
	if apierrors.IsNotFound(err) {
		return trustBundleAbsent, nil
	}
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(sec.Data[trustBundleFileName])
	return name + ":" + hex.EncodeToString(sum[:16]), nil
}

func applyTrustBundleAnnotation(pod *corev1.Pod, fp string) {
	if pod == nil {
		return
	}
	if pod.Annotations == nil {
		pod.Annotations = map[string]string{}
	}
	pod.Annotations[AnnotationTrustBundle] = fp
}

func trustBundlePodNeedsRecreate(pod *corev1.Pod, wantFP string, autoReload bool) bool {
	if !autoReload || pod == nil {
		return false
	}
	got := ""
	if pod.Annotations != nil {
		got = pod.Annotations[AnnotationTrustBundle]
	}
	return got != wantFP
}

// AppendTrustBundle mounts {instance}-ca-certificate-bundle when the Secret exists.
func AppendTrustBundle(
	ctx context.Context,
	c client.Client,
	h *cluster.Handle,
	vols []corev1.Volume,
	mounts []corev1.VolumeMount,
	env []corev1.EnvVar,
) ([]corev1.Volume, []corev1.VolumeMount, []corev1.EnvVar, error) {
	return cluster.AppendTrustBundle(ctx, c, h, trustBundleVolumeName, trustBundleMountPath, trustBundleFileName, vols, mounts, env)
}
