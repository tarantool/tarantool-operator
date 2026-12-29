package workload

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
)

func TestIMAppBinary(t *testing.T) {
	t.Parallel()
	if imAppBinary(nil) != defaultIMChild {
		t.Fatal("nil container")
	}
	c := &corev1.Container{Command: []string{"/message-queue-ee/tarantool"}}
	if got := imAppBinary(c); got != "/message-queue-ee/tarantool" {
		t.Fatalf("got %q", got)
	}
}

func TestApplyInstanceManager_CustomAppBinary(t *testing.T) {
	t.Parallel()
	pod := &corev1.Pod{
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{{
				Name:    "tarantool",
				Image:   "app:1.0.0",
				Command: []string{"/opt/app/tarantool"},
			}},
		},
	}
	applyInstanceManager(pod, "op:dev")
	child := pod.Spec.Containers[0].Command[len(pod.Spec.Containers[0].Command)-1]
	if child != "/opt/app/tarantool" {
		t.Fatalf("child=%q", child)
	}
}
