package config

import (
	corev1 "k8s.io/api/core/v1"

	"tarantool-operator/pkg/sdk/cluster"
)

const (
	envTTConfig            = "TT_CONFIG"
	FileConfigMountPath    = "/etc/tarantool/config.yml"
	fileConfigMountDir     = "/etc/tarantool"
	fileConfigVolumeName   = "cluster-config"
	fileConfigConfigMapKey = "config.yml"
)

// UsesFileConfig reports whether instances read cluster config from a mounted file (CE file delivery).
func UsesFileConfig(h *cluster.Handle) bool {
	return publishMode(h) == PublishModeFile
}

// FileConfigEnv wires TT_CONFIG for file-mode instances.
func FileConfigEnv(h *cluster.Handle) []corev1.EnvVar {
	if !UsesFileConfig(h) {
		return nil
	}
	return []corev1.EnvVar{{Name: envTTConfig, Value: FileConfigMountPath}}
}

// FileConfigVolume mounts operator-rendered config.yml from the cluster ConfigMap.
func FileConfigVolume(h *cluster.Handle) corev1.Volume {
	return corev1.Volume{
		Name: fileConfigVolumeName,
		VolumeSource: corev1.VolumeSource{
			ConfigMap: &corev1.ConfigMapVolumeSource{
				LocalObjectReference: corev1.LocalObjectReference{Name: ConfigMapName(h)},
				Items: []corev1.KeyToPath{{
					Key:  fileConfigConfigMapKey,
					Path: fileConfigConfigMapKey,
				}},
			},
		},
	}
}

// FileConfigVolumeMount returns the read-only mount for FileConfigVolume.
// Mount the ConfigMap as a directory (no subPath) to avoid kubelet subPath races
// when the ConfigMap is updated while pods start.
func FileConfigVolumeMount() corev1.VolumeMount {
	return corev1.VolumeMount{
		Name:      fileConfigVolumeName,
		MountPath: fileConfigMountDir,
		ReadOnly:  true,
	}
}

func podHasFileConfigEnv(pod *corev1.Pod, h *cluster.Handle) bool {
	if !UsesFileConfig(h) {
		return true
	}
	for _, c := range pod.Spec.Containers {
		hasEnv := false
		for _, e := range c.Env {
			if e.Name == envTTConfig && e.Value == FileConfigMountPath {
				hasEnv = true
				break
			}
		}
		if !hasEnv {
			continue
		}
		for _, m := range c.VolumeMounts {
			if m.Name == fileConfigVolumeName && (m.MountPath == fileConfigMountDir || m.MountPath == FileConfigMountPath) {
				return true
			}
		}
	}
	return false
}
