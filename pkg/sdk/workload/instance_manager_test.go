package workload

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
)

func TestApplyInstanceManager(t *testing.T) {
	t.Parallel()
	pod := &corev1.Pod{
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{{
				Name:  "tarantool",
				Image: "tarantool-app:3.2.0",
			}},
		},
	}
	applyInstanceManager(pod, "tarantool-operator:dev")
	if len(pod.Spec.InitContainers) != 1 || pod.Spec.InitContainers[0].Name != imInitName {
		t.Fatalf("init: %+v", pod.Spec.InitContainers)
	}
	c := pod.Spec.Containers[0]
	if len(c.Command) < 3 || c.Command[0] != imBinaryPath {
		t.Fatalf("command=%v", c.Command)
	}
	if c.ReadinessProbe == nil || c.ReadinessProbe.HTTPGet == nil {
		t.Fatal("expected HTTP readiness")
	}
	hasPODIP := false
	for _, e := range c.Env {
		if e.Name == "POD_IP" && e.ValueFrom != nil && e.ValueFrom.FieldRef != nil {
			hasPODIP = true
		}
	}
	if !hasPODIP {
		t.Fatal("expected POD_IP downward API env")
	}

	plain := &corev1.Pod{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "tarantool"}}}}
	applyInstanceManager(plain, "")
	if len(plain.Spec.InitContainers) != 0 {
		t.Fatal("empty image must skip wrap")
	}
}

func TestInstanceManagerPodNeedsRecreate(t *testing.T) {
	t.Parallel()
	plain := &corev1.Pod{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "tarantool"}}}}
	if !instanceManagerPodNeedsRecreate(plain, "op:1") {
		t.Fatal("plain pod must recreate when IM image set")
	}
	withIM := &corev1.Pod{Spec: corev1.PodSpec{
		InitContainers: []corev1.Container{{Name: imInitName, Image: "op:1"}},
		Containers: []corev1.Container{{
			Name:    "tarantool",
			Command: []string{imBinaryPath, "--probe-addr", ":8083", "--iproto-addr", "auto", "--role-interval", "5s", "--", defaultIMChild},
		}},
	}}
	if instanceManagerPodNeedsRecreate(withIM, "op:1") {
		t.Fatal("matching IM pod must not recreate")
	}
	noRole := withIM.DeepCopy()
	noRole.Spec.Containers[0].Command = []string{imBinaryPath, "--probe-addr", ":8083", "--", defaultIMChild}
	if !instanceManagerPodNeedsRecreate(noRole, "op:1") {
		t.Fatal("missing --role-interval must recreate")
	}
	if !instanceManagerPodNeedsRecreate(withIM, "op:2") {
		t.Fatal("IM image change must recreate")
	}
	if instanceManagerPodNeedsRecreate(plain, "") {
		t.Fatal("empty image: no recreate signal")
	}
}
