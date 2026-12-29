package workload

import (
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

const (
	imVolumeName           = "tarantool-im"
	imMountPath            = "/im"
	imBinaryPath           = "/im/tarantool-im"
	imProbePort            = int32(8083)
	defaultIMChild         = "/usr/bin/tarantool"
	imInitName             = "install-tarantool-im"
	containerNameTarantool = "tarantool"
)

// InstanceManagerImage trims the operator --instance-manager-image value.
func InstanceManagerImage(imImage string) string {
	return strings.TrimSpace(imImage)
}

// instanceManagerPodNeedsRecreate when the pod is missing IM, install image drifted, or IM flags drifted.
func instanceManagerPodNeedsRecreate(pod *corev1.Pod, imImage string) bool {
	if pod == nil {
		return false
	}
	img := InstanceManagerImage(imImage)
	if img == "" {
		return false
	}
	have, haveImg := false, ""
	for i := range pod.Spec.InitContainers {
		ic := &pod.Spec.InitContainers[i]
		if ic.Name == imInitName {
			have = true
			haveImg = ic.Image
			break
		}
	}
	if !have || haveImg != img {
		return true
	}
	for i := range pod.Spec.Containers {
		c := &pod.Spec.Containers[i]
		if c.Name != containerNameTarantool {
			continue
		}
		joined := strings.Join(c.Command, " ")
		if !strings.Contains(joined, imBinaryPath) || !strings.Contains(joined, "--role-interval") {
			return true
		}
		return false
	}
	return true
}

// applyInstanceManager wraps the tarantool container with tarantool-im (how storage/router pods run).
// No-op when imImage is empty (unit tests without a configured operator image).
func applyInstanceManager(pod *corev1.Pod, imImage string) {
	if pod == nil {
		return
	}
	img := InstanceManagerImage(imImage)
	if img == "" {
		return
	}
	pod.Spec.Volumes = append(pod.Spec.Volumes, corev1.Volume{
		Name: imVolumeName,
		VolumeSource: corev1.VolumeSource{
			EmptyDir: &corev1.EmptyDirVolumeSource{},
		},
	})
	pod.Spec.InitContainers = append(pod.Spec.InitContainers, corev1.Container{
		Name:            imInitName,
		Image:           img,
		ImagePullPolicy: corev1.PullIfNotPresent,
		Command:         []string{"cp", "/tarantool-im", imBinaryPath},
		VolumeMounts: []corev1.VolumeMount{{
			Name: imVolumeName, MountPath: imMountPath,
		}},
	})
	for i := range pod.Spec.Containers {
		c := &pod.Spec.Containers[i]
		if c.Name != containerNameTarantool {
			continue
		}
		c.VolumeMounts = append(c.VolumeMounts, corev1.VolumeMount{
			Name: imVolumeName, MountPath: imMountPath,
		})
		c.Env = append(c.Env, corev1.EnvVar{
			Name: "POD_IP",
			ValueFrom: &corev1.EnvVarSource{
				FieldRef: &corev1.ObjectFieldSelector{FieldPath: "status.podIP"},
			},
		})
		child := imAppBinary(c)
		c.Command = []string{
			imBinaryPath,
			"--probe-addr", ":8083",
			"--iproto-addr", "auto",
			"--role-interval", "5s",
			"--", child,
		}
		c.Args = nil
		c.Ports = append(c.Ports, corev1.ContainerPort{Name: "im-probe", ContainerPort: imProbePort})
		c.ReadinessProbe = &corev1.Probe{
			ProbeHandler: corev1.ProbeHandler{
				HTTPGet: &corev1.HTTPGetAction{
					Path: "/readyz",
					Port: intstr.FromInt32(imProbePort),
				},
			},
			InitialDelaySeconds: 5,
			PeriodSeconds:       5,
		}
		c.LivenessProbe = &corev1.Probe{
			ProbeHandler: corev1.ProbeHandler{
				HTTPGet: &corev1.HTTPGetAction{
					Path: "/healthz",
					Port: intstr.FromInt32(imProbePort),
				},
			},
			InitialDelaySeconds: 15,
			PeriodSeconds:       10,
		}
	}
}
