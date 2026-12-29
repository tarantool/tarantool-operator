package k8sbuild

import (
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

// ObjectMeta is the single construction site for owned resource metadata.
func ObjectMeta(name, namespace string, labels map[string]string) metav1.ObjectMeta {
	return metav1.ObjectMeta{
		Name:      name,
		Namespace: namespace,
		Labels:    labels,
	}
}

// HTTPProbe builds an HTTP readiness/liveness probe (plain HTTP, not TLS).
// Prefer this for Tarantool iproto when TLS is on: TCP to :3301 makes kubelet
// dial without SSL and floods SSL_write errors in instance logs.
func HTTPProbe(path string, port, initialDelay, period int32) *corev1.Probe {
	return &corev1.Probe{
		ProbeHandler: corev1.ProbeHandler{
			HTTPGet: &corev1.HTTPGetAction{
				Path: path,
				Port: intstr.FromInt32(port),
			},
		},
		InitialDelaySeconds: initialDelay,
		PeriodSeconds:       period,
	}
}

// OneShotJobSpec is the single construction site for ops JobSpecs.
func OneShotJobSpec(backoff, ttl int32, podSpec corev1.PodSpec) batchv1.JobSpec {
	return batchv1.JobSpec{
		BackoffLimit:            &backoff,
		TTLSecondsAfterFinished: &ttl,
		Template: corev1.PodTemplateSpec{
			Spec: podSpec,
		},
	}
}

// NeverRestartPodSpec is the single construction site for one-shot Job pods.
func NeverRestartPodSpec(sa string, containers []corev1.Container, volumes []corev1.Volume) corev1.PodSpec {
	return podSpec(corev1.RestartPolicyNever, sa, containers, volumes)
}

// OnFailurePodSpec is for CronJob/Job pods that should retry the container.
func OnFailurePodSpec(sa string, containers []corev1.Container, volumes []corev1.Volume) corev1.PodSpec {
	return podSpec(corev1.RestartPolicyOnFailure, sa, containers, volumes)
}

// AlwaysPodSpec is the single construction site for long-running workload pods.
func AlwaysPodSpec(containers []corev1.Container, volumes []corev1.Volume) corev1.PodSpec {
	return podSpec(corev1.RestartPolicyAlways, "", containers, volumes)
}

func podSpec(policy corev1.RestartPolicy, sa string, containers []corev1.Container, volumes []corev1.Volume) corev1.PodSpec {
	ndots := "2"
	return corev1.PodSpec{
		RestartPolicy:      policy,
		ServiceAccountName: sa,
		Containers:         containers,
		Volumes:            volumes,
		// Default ndots:5 makes name.ns.svc.cluster.local (4 dots) relative and
		// burns resolver time on search domains — FQDN curls then hit 408.
		DNSConfig: &corev1.PodDNSConfig{
			Options: []corev1.PodDNSConfigOption{{Name: "ndots", Value: &ndots}},
		},
	}
}

// ReadOnlyMount is the single construction site for read-only volume mounts.
func ReadOnlyMount(name, mountPath string) corev1.VolumeMount {
	return corev1.VolumeMount{Name: name, MountPath: mountPath, ReadOnly: true}
}
