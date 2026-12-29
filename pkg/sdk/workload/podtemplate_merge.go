package workload

import (
	"encoding/json"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/util/strategicpatch"
)

// MergePodTemplateSpec applies a Kubernetes strategic merge patch (RFC §2 podTemplate).
func MergePodTemplateSpec(base, overlay corev1.PodTemplateSpec) (corev1.PodTemplateSpec, error) {
	if apiequality.Semantic.DeepEqual(overlay, corev1.PodTemplateSpec{}) {
		return base, nil
	}
	baseBytes, err := json.Marshal(base)
	if err != nil {
		return base, fmt.Errorf("marshal base pod template: %w", err)
	}
	overlayBytes, err := overlayPatch(overlay)
	if err != nil {
		return base, err
	}
	merged, err := strategicpatch.StrategicMergePatch(baseBytes, overlayBytes, corev1.PodTemplateSpec{})
	if err != nil {
		return base, fmt.Errorf("strategic merge pod template: %w", err)
	}
	var out corev1.PodTemplateSpec
	if err := json.Unmarshal(merged, &out); err != nil {
		return base, fmt.Errorf("unmarshal merged pod template: %w", err)
	}
	return out, nil
}

// overlayPatch marshals the overlay for the strategic merge. PodSpec.Containers
// has no omitempty, so an overlay without containers would marshal as
// "containers": null, and the merge would delete the base containers.
func overlayPatch(overlay corev1.PodTemplateSpec) ([]byte, error) {
	raw, err := json.Marshal(overlay)
	if err != nil {
		return nil, fmt.Errorf("marshal overlay pod template: %w", err)
	}
	if len(overlay.Spec.Containers) > 0 {
		return raw, nil
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("decode overlay pod template: %w", err)
	}
	if spec, ok := doc["spec"].(map[string]any); ok {
		delete(spec, "containers")
	}
	out, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("encode overlay pod template: %w", err)
	}
	return out, nil
}

// ApplyPodTemplateOverlay merges overlay onto pod (spec + labels/annotations).
func ApplyPodTemplateOverlay(pod *corev1.Pod, overlay *corev1.PodTemplateSpec) error {
	if pod == nil || overlay == nil {
		return nil
	}
	baseMeta := *pod.ObjectMeta.DeepCopy()
	base := corev1.PodTemplateSpec{
		ObjectMeta: baseMeta,
		Spec:       *pod.Spec.DeepCopy(),
	}
	merged, err := MergePodTemplateSpec(base, *overlay)
	if err != nil {
		return err
	}
	if merged.Labels != nil {
		if pod.Labels == nil {
			pod.Labels = map[string]string{}
		}
		for k, v := range merged.Labels {
			pod.Labels[k] = v
		}
	}
	if merged.Annotations != nil {
		if pod.Annotations == nil {
			pod.Annotations = map[string]string{}
		}
		for k, v := range merged.Annotations {
			pod.Annotations[k] = v
		}
	}
	pod.Spec = merged.Spec
	return nil
}
