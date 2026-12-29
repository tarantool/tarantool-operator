package workload

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"

	corev1 "k8s.io/api/core/v1"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/platform"
)

type annotationKV struct {
	K string `json:"K"`
	V string `json:"V"`
}

func isOperatorManagedAnnotation(key string) bool {
	return platform.IsOperatorManaged(key)
}

func platformAnnotationsForRole(h *cluster.Handle, role string) map[string]string {
	if h == nil {
		return nil
	}
	var raw map[string]string
	switch role {
	case RoleStorage:
		raw = h.Plat.Storage.TemplateAnnotations
	case RoleRouter:
		raw = h.Plat.Router.TemplateAnnotations
	}
	return filterUserAnnotations(raw)
}

func filterUserAnnotations(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		if isOperatorManagedAnnotation(k) {
			continue
		}
		out[k] = v
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func applyPodTemplateAnnotations(pod *corev1.Pod, anns map[string]string) {
	if pod == nil || len(anns) == 0 {
		return
	}
	if pod.Annotations == nil {
		pod.Annotations = map[string]string{}
	}
	for k, v := range anns {
		pod.Annotations[k] = v
	}
}

func annotationsFingerprint(anns map[string]string) string {
	if len(anns) == 0 {
		return ""
	}
	keys := make([]string, 0, len(anns))
	for k := range anns {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	pairs := make([]annotationKV, 0, len(keys))
	for _, k := range keys {
		pairs = append(pairs, annotationKV{k, anns[k]})
	}
	raw, err := json.Marshal(pairs)
	if err != nil {
		return "err:" + err.Error()
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

func roleAnnotationsFingerprint(h *cluster.Handle) string {
	if h == nil {
		return ""
	}
	parts := []string{}
	if v := annotationsFingerprint(platformAnnotationsForRole(h, RoleStorage)); v != "" {
		parts = append(parts, "s="+v)
	}
	if v := annotationsFingerprint(platformAnnotationsForRole(h, RoleRouter)); v != "" {
		parts = append(parts, "r="+v)
	}
	return strings.Join(parts, ",")
}
