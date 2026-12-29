package cluster

import (
	"context"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const trustBundleSuffix = "-ca-certificate-bundle"

// TrustBundleSecretName is Spec.trustBundle.existingSecret, else {instance}-ca-certificate-bundle.
func TrustBundleSecretName(h *Handle) string {
	if h == nil {
		return ""
	}
	if byo := strings.TrimSpace(h.Plat.TrustBundle.ExistingSecret); byo != "" {
		return byo
	}
	return h.Instance() + trustBundleSuffix
}

// TrustBundlePresent reports whether the optional CA bundle Secret exists.
func TrustBundlePresent(ctx context.Context, c client.Client, h *Handle) (string, bool, error) {
	name := TrustBundleSecretName(h)
	if name == "" || h == nil {
		return "", false, nil
	}
	_, ok, err := GetSecret(ctx, c, h.Namespace(), name)
	return name, ok, err
}

// TrustBundleMount appends volume/mount/env for an existing CA bundle Secret.
func TrustBundleMount(
	secretName, volumeName, mountPath, fileName string,
	vols []corev1.Volume,
	mounts []corev1.VolumeMount,
	env []corev1.EnvVar,
) ([]corev1.Volume, []corev1.VolumeMount, []corev1.EnvVar) {
	vols = append(vols, corev1.Volume{
		Name: volumeName,
		VolumeSource: corev1.VolumeSource{
			Secret: &corev1.SecretVolumeSource{
				SecretName: secretName,
				Items:      []corev1.KeyToPath{{Key: fileName, Path: fileName}},
			},
		},
	})
	mounts = append(mounts, corev1.VolumeMount{
		Name:      volumeName,
		MountPath: mountPath,
		ReadOnly:  true,
	})
	path := mountPath + "/" + fileName
	env = append(env,
		corev1.EnvVar{Name: "SSL_CERT_FILE", Value: path},
		corev1.EnvVar{Name: "CURL_CA_BUNDLE", Value: path},
		corev1.EnvVar{Name: "AWS_CA_BUNDLE", Value: path},
		corev1.EnvVar{Name: "REQUESTS_CA_BUNDLE", Value: path},
	)
	return vols, mounts, env
}

// AppendTrustBundle mounts the optional CA bundle Secret when it exists.
func AppendTrustBundle(
	ctx context.Context,
	c client.Client,
	h *Handle,
	volumeName, mountPath, fileName string,
	vols []corev1.Volume,
	mounts []corev1.VolumeMount,
	env []corev1.EnvVar,
) ([]corev1.Volume, []corev1.VolumeMount, []corev1.EnvVar, error) {
	name, ok, err := TrustBundlePresent(ctx, c, h)
	if err != nil {
		return vols, mounts, env, err
	}
	if !ok {
		return vols, mounts, env, nil
	}
	vols, mounts, env = TrustBundleMount(name, volumeName, mountPath, fileName, vols, mounts, env)
	return vols, mounts, env, nil
}
