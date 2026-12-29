package k8sbuild_test

import (
	"testing"

	corev1 "k8s.io/api/core/v1"

	"tarantool-operator/pkg/sdk/k8sbuild"
)

func TestObjectMeta(t *testing.T) {
	t.Parallel()
	labels := map[string]string{"app": "x"}
	m := k8sbuild.ObjectMeta("n", "ns", labels)
	if m.Name != "n" || m.Namespace != "ns" || m.Labels["app"] != "x" {
		t.Fatalf("meta=%+v", m)
	}
}

func TestHTTPProbe(t *testing.T) {
	t.Parallel()
	p := k8sbuild.HTTPProbe("/metrics", 8082, 5, 10)
	if p.HTTPGet == nil || p.HTTPGet.Path != "/metrics" || p.HTTPGet.Port.IntVal != 8082 {
		t.Fatalf("http=%+v", p.HTTPGet)
	}
	if p.TCPSocket != nil {
		t.Fatalf("unexpected tcp=%+v", p.TCPSocket)
	}
	if p.InitialDelaySeconds != 5 || p.PeriodSeconds != 10 {
		t.Fatalf("timing=%+v", p)
	}
}

func TestOneShotJobSpec(t *testing.T) {
	t.Parallel()
	pod := k8sbuild.NeverRestartPodSpec("sa", nil, nil)
	spec := k8sbuild.OneShotJobSpec(2, 0, pod)
	if spec.BackoffLimit == nil || *spec.BackoffLimit != 2 {
		t.Fatalf("backoff=%v", spec.BackoffLimit)
	}
	if spec.TTLSecondsAfterFinished == nil || *spec.TTLSecondsAfterFinished != 0 {
		t.Fatalf("ttl=%v", spec.TTLSecondsAfterFinished)
	}
	if spec.Template.Spec.RestartPolicy != corev1.RestartPolicyNever {
		t.Fatalf("pod=%+v", spec.Template.Spec)
	}
}

func TestNeverRestartPodSpec(t *testing.T) {
	t.Parallel()
	ct := []corev1.Container{{Name: "c"}}
	vols := []corev1.Volume{{Name: "v"}}
	p := k8sbuild.NeverRestartPodSpec("sa", ct, vols)
	if p.RestartPolicy != corev1.RestartPolicyNever || p.ServiceAccountName != "sa" {
		t.Fatalf("pod=%+v", p)
	}
	if len(p.Containers) != 1 || len(p.Volumes) != 1 {
		t.Fatalf("containers=%d volumes=%d", len(p.Containers), len(p.Volumes))
	}
}

func TestOnFailurePodSpec(t *testing.T) {
	t.Parallel()
	p := k8sbuild.OnFailurePodSpec("sa", nil, nil)
	if p.RestartPolicy != corev1.RestartPolicyOnFailure || p.ServiceAccountName != "sa" {
		t.Fatalf("pod=%+v", p)
	}
}

func TestAlwaysPodSpec(t *testing.T) {
	t.Parallel()
	p := k8sbuild.AlwaysPodSpec([]corev1.Container{{Name: "main"}}, nil)
	if p.RestartPolicy != corev1.RestartPolicyAlways || p.ServiceAccountName != "" {
		t.Fatalf("pod=%+v", p)
	}
	if len(p.Containers) != 1 || p.Containers[0].Name != "main" {
		t.Fatalf("containers=%v", p.Containers)
	}
	if p.DNSConfig == nil || len(p.DNSConfig.Options) != 1 || p.DNSConfig.Options[0].Name != "ndots" {
		t.Fatalf("dnsConfig=%+v", p.DNSConfig)
	}
	if p.DNSConfig.Options[0].Value == nil || *p.DNSConfig.Options[0].Value != "2" {
		t.Fatalf("ndots=%v", p.DNSConfig.Options[0].Value)
	}
}

func TestReadOnlyMount(t *testing.T) {
	t.Parallel()
	m := k8sbuild.ReadOnlyMount("cfg", "/etc/cfg")
	if m.Name != "cfg" || m.MountPath != "/etc/cfg" || !m.ReadOnly {
		t.Fatalf("mount=%+v", m)
	}
}
