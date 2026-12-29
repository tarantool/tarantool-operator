package workload

import (
	"testing"

	corev1 "k8s.io/api/core/v1"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/platform"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

func TestAnnotationsHelpers(t *testing.T) {
	t.Parallel()
	if isOperatorManagedAnnotation(platform.Domain+"/x") != true {
		t.Fatal("managed")
	}
	if isOperatorManagedAnnotation("user.io/x") {
		t.Fatal("user")
	}
	if filterUserAnnotations(nil) != nil {
		t.Fatal("nil")
	}
	filtered := filterUserAnnotations(map[string]string{
		"user.io/a":               "1",
		platform.Domain + "/skip": "x",
	})
	if len(filtered) != 1 || filtered["user.io/a"] != "1" {
		t.Fatalf("%v", filtered)
	}
	if filterUserAnnotations(map[string]string{platform.Domain + "/only": "1"}) != nil {
		t.Fatal("all filtered")
	}

	h := &cluster.Handle{Plat: sdktypes.PlatformSpec{
		Storage: sdktypes.RolePodSpec{
			TemplateAnnotations: map[string]string{"user.io/s": "1", platform.Domain + "/x": "no"},
		},
		Router: sdktypes.RolePodSpec{TemplateAnnotations: map[string]string{"user.io/r": "1"}},
	}}
	if platformAnnotationsForRole(nil, RoleStorage) != nil {
		t.Fatal("nil h")
	}
	for _, role := range []string{RoleStorage, RoleRouter} {
		if platformAnnotationsForRole(h, role) == nil {
			t.Fatalf("role %s", role)
		}
	}
	anns := platformAnnotationsForRole(h, RoleStorage)
	if anns["user.io/s"] != "1" {
		t.Fatalf("%v", anns)
	}
	pod := &corev1.Pod{}
	applyPodTemplateAnnotations(nil, anns)
	applyPodTemplateAnnotations(pod, anns)
	if pod.Annotations["user.io/s"] != "1" {
		t.Fatal(pod.Annotations)
	}
	if annotationsFingerprint(nil) != "" {
		t.Fatal("empty fp")
	}
	fp := annotationsFingerprint(map[string]string{"b": "2", "a": "1"})
	if fp == "" || fp != annotationsFingerprint(map[string]string{"a": "1", "b": "2"}) {
		t.Fatal(fp)
	}
	if roleAnnotationsFingerprint(nil) != "" {
		t.Fatal("nil")
	}
	if roleAnnotationsFingerprint(h) == "" {
		t.Fatal("expected fp")
	}
}
