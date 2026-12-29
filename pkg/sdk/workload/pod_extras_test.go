package workload

import (
	"testing"

	corev1 "k8s.io/api/core/v1"

	sdktypes "tarantool-operator/pkg/sdk/types"
)

func TestPodExtrasFingerprint_Empty(t *testing.T) {
	if podExtrasFingerprint(sdktypes.PodExtras{}) != "" {
		t.Fatal("empty extras should have empty fingerprint")
	}
}

func TestPodExtrasNeedRecreate(t *testing.T) {
	want := sdktypes.PodExtras{
		Containers: []corev1.Container{{Name: "exporter", Image: "prom:1"}},
	}
	pod := &corev1.Pod{}
	if !podExtrasNeedRecreate(pod, want) {
		t.Fatal("missing annotation should need recreate")
	}
	applyPodExtras(&pod.Spec, "tarantool", want, &pod.ObjectMeta)
	if podExtrasNeedRecreate(pod, want) {
		t.Fatal("matching extras should not need recreate")
	}
	want.Containers[0].Image = "prom:2"
	if !podExtrasNeedRecreate(pod, want) {
		t.Fatal("changed extras should need recreate")
	}
}

func TestApplyPodExtras_MainContainer(t *testing.T) {
	spec := corev1.PodSpec{Containers: []corev1.Container{{Name: "tarantool"}}}
	extras := sdktypes.PodExtras{
		Env:          []corev1.EnvVar{{Name: "FOO", Value: "bar"}},
		VolumeMounts: []corev1.VolumeMount{{Name: "extra", MountPath: "/extra"}},
		Containers:   []corev1.Container{{Name: "side", Image: "side:1"}},
	}
	applyPodExtras(&spec, "tarantool", extras, nil)
	if len(spec.Containers) != 2 {
		t.Fatalf("containers=%d", len(spec.Containers))
	}
	if spec.Containers[0].Env[0].Name != "FOO" {
		t.Fatalf("env=%v", spec.Containers[0].Env)
	}
}
