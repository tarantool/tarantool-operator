package config

import (
	"testing"

	corev1 "k8s.io/api/core/v1"

	"tarantool-operator/pkg/sdk/cluster"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

func TestAppPodNeedsCentralConfigRecreate_FileMode(t *testing.T) {
	t.Parallel()
	h := fixtureHandle("demo", true, 1, 1, 1, 1)
	h.Config.Publish = sdktypes.PublishTarget{Mode: PublishModeFile}

	pod := &corev1.Pod{Spec: corev1.PodSpec{Containers: []corev1.Container{{
		Name:         "app",
		Env:          append(CredentialEnv(h), FileConfigEnv(h)...),
		VolumeMounts: []corev1.VolumeMount{FileConfigVolumeMount()},
	}}}}
	if AppPodNeedsCentralConfigRecreate(pod, h) {
		t.Fatal("file config pod should not need recreate")
	}

	bare := &corev1.Pod{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app"}}}}
	if !AppPodNeedsCentralConfigRecreate(bare, h) {
		t.Fatal("missing file config should trigger recreate")
	}
}

func TestUsesFileConfig(t *testing.T) {
	t.Parallel()
	h := &cluster.Handle{Config: sdktypes.ConfigDesire{Publish: sdktypes.PublishTarget{Mode: PublishModeFile}}}
	if !UsesFileConfig(h) {
		t.Fatal("expected file mode")
	}
	h.Config.Publish.Mode = "other"
	if UsesFileConfig(h) {
		t.Fatal("other mode is not file mode")
	}
}
