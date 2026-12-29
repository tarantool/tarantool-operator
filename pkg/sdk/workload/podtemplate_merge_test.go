package workload

import (
	"encoding/json"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestMergePodTemplateSpec_Resources(t *testing.T) {
	base := corev1.PodTemplateSpec{
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{{
				Name:  "tarantool",
				Image: "img:1",
			}},
		},
	}
	overlay := corev1.PodTemplateSpec{
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{{
				Name: "tarantool",
				Resources: corev1.ResourceRequirements{
					Requests: corev1.ResourceList{
						corev1.ResourceMemory: resource.MustParse("1Gi"),
					},
				},
			}},
		},
	}
	merged, err := MergePodTemplateSpec(base, overlay)
	if err != nil {
		t.Fatal(err)
	}
	if len(merged.Spec.Containers) != 1 {
		t.Fatalf("containers: %d", len(merged.Spec.Containers))
	}
	if merged.Spec.Containers[0].Image != "img:1" {
		t.Fatalf("image overwritten: %q", merged.Spec.Containers[0].Image)
	}
	if merged.Spec.Containers[0].Resources.Requests.Memory().Cmp(resource.MustParse("1Gi")) != 0 {
		t.Fatalf("resources not merged: %v", merged.Spec.Containers[0].Resources.Requests)
	}
}

func TestMergePodTemplateSpec_Labels(t *testing.T) {
	base := corev1.PodTemplateSpec{
		ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"a": "1"}},
	}
	overlay := corev1.PodTemplateSpec{
		ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"b": "2"}},
	}
	merged, err := MergePodTemplateSpec(base, overlay)
	if err != nil {
		t.Fatal(err)
	}
	if merged.Labels["a"] != "1" || merged.Labels["b"] != "2" {
		t.Fatalf("labels: %v", merged.Labels)
	}
	_, _ = json.Marshal(merged)
}

func mergeBase() corev1.PodTemplateSpec {
	return corev1.PodTemplateSpec{Spec: corev1.PodSpec{
		Containers: []corev1.Container{{Name: "app", Image: "tarantool:3"}},
	}}
}

func TestMergePodTemplateSpec_KeepsBaseContainers(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		overlay corev1.PodTemplateSpec
		check   func(t *testing.T, got corev1.PodSpec)
	}{
		{
			name:    "node selector only",
			overlay: corev1.PodTemplateSpec{Spec: corev1.PodSpec{NodeSelector: map[string]string{"disk": "ssd"}}},
			check: func(t *testing.T, got corev1.PodSpec) {
				if got.NodeSelector["disk"] != "ssd" {
					t.Fatalf("nodeSelector = %v", got.NodeSelector)
				}
			},
		},
		{
			name:    "tolerations only",
			overlay: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Tolerations: []corev1.Toleration{{Key: "k", Operator: corev1.TolerationOpExists}}}},
			check: func(t *testing.T, got corev1.PodSpec) {
				if len(got.Tolerations) != 1 {
					t.Fatalf("tolerations = %v", got.Tolerations)
				}
			},
		},
		{
			name:    "init container only",
			overlay: corev1.PodTemplateSpec{Spec: corev1.PodSpec{InitContainers: []corev1.Container{{Name: "init", Image: "busybox"}}}},
			check: func(t *testing.T, got corev1.PodSpec) {
				if len(got.InitContainers) != 1 {
					t.Fatalf("initContainers = %v", got.InitContainers)
				}
			},
		},
		{
			name:    "volume only",
			overlay: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Volumes: []corev1.Volume{{Name: "extra"}}}},
			check: func(t *testing.T, got corev1.PodSpec) {
				if len(got.Volumes) != 1 {
					t.Fatalf("volumes = %v", got.Volumes)
				}
			},
		},
		{
			name:    "service account only",
			overlay: corev1.PodTemplateSpec{Spec: corev1.PodSpec{ServiceAccountName: "sa"}},
			check: func(t *testing.T, got corev1.PodSpec) {
				if got.ServiceAccountName != "sa" {
					t.Fatalf("serviceAccountName = %q", got.ServiceAccountName)
				}
			},
		},
		{
			name:    "priority class only",
			overlay: corev1.PodTemplateSpec{Spec: corev1.PodSpec{PriorityClassName: "high"}},
			check: func(t *testing.T, got corev1.PodSpec) {
				if got.PriorityClassName != "high" {
					t.Fatalf("priorityClassName = %q", got.PriorityClassName)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := MergePodTemplateSpec(mergeBase(), tc.overlay)
			if err != nil {
				t.Fatalf("merge: %v", err)
			}
			if len(got.Spec.Containers) != 1 || got.Spec.Containers[0].Name != "app" {
				t.Fatalf("base containers lost: %v", got.Spec.Containers)
			}
			tc.check(t, got.Spec)
		})
	}
}
