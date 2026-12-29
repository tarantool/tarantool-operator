package workload

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"tarantool-operator/pkg/sdk/cluster"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"tarantool-operator/pkg/sdk/platform"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

// AnnotationPodExtrasFP records the last applied user pod extras fingerprint on a pod.
const AnnotationPodExtrasFP = platform.AnnPodExtrasFP

func storageExtras(h *cluster.Handle) sdktypes.PodExtras {
	if h == nil {
		return sdktypes.PodExtras{}
	}
	return h.Plat.Storage.PodExtras
}

func routerExtras(h *cluster.Handle) sdktypes.PodExtras {
	if h == nil {
		return sdktypes.PodExtras{}
	}
	return h.Plat.Router.PodExtras
}

func roleExtras(h *cluster.Handle, role string) sdktypes.PodExtras {
	switch role {
	case RoleStorage:
		return storageExtras(h)
	case RoleRouter:
		return routerExtras(h)
	default:
		return sdktypes.PodExtras{}
	}
}

// podExtrasSnapshot mirrors PodExtras for stable JSON fingerprinting.
type podExtrasSnapshot struct {
	InitContainers []corev1.Container   `json:"initContainers,omitempty"`
	Containers     []corev1.Container   `json:"containers,omitempty"`
	Volumes        []corev1.Volume      `json:"volumes,omitempty"`
	VolumeMounts   []corev1.VolumeMount `json:"volumeMounts,omitempty"`
	Env            []corev1.EnvVar      `json:"env,omitempty"`
}

func podExtrasFingerprint(ex sdktypes.PodExtras) string {
	if len(ex.InitContainers) == 0 && len(ex.Containers) == 0 && len(ex.Volumes) == 0 &&
		len(ex.VolumeMounts) == 0 && len(ex.Env) == 0 {
		return ""
	}
	snap := podExtrasSnapshot{
		InitContainers: ex.InitContainers,
		Containers:     ex.Containers,
		Volumes:        ex.Volumes,
		VolumeMounts:   ex.VolumeMounts,
		Env:            ex.Env,
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		return "err"
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

func podExtrasNeedRecreate(pod *corev1.Pod, want sdktypes.PodExtras) bool {
	wantFP := podExtrasFingerprint(want)
	gotFP := ""
	if pod != nil && pod.Annotations != nil {
		gotFP = pod.Annotations[AnnotationPodExtrasFP]
	}
	return wantFP != gotFP
}

func mergePodExtrasMutator(h *cluster.Handle, role, podName string, base sdktypes.PodExtras) (sdktypes.PodExtras, error) {
	if h == nil {
		return base, nil
	}
	vols, mounts, sides, err := h.MutatorOrNop().ExtraPodSpec(role, podName)
	if err != nil {
		return base, err
	}
	if len(vols) == 0 && len(mounts) == 0 && len(sides) == 0 {
		return base, nil
	}
	out := base
	out.Volumes = append(append([]corev1.Volume(nil), base.Volumes...), vols...)
	out.VolumeMounts = append(append([]corev1.VolumeMount(nil), base.VolumeMounts...), mounts...)
	out.Containers = append(append([]corev1.Container(nil), base.Containers...), sides...)
	return out, nil
}

func applyPodExtras(spec *corev1.PodSpec, mainContainer string, extras sdktypes.PodExtras, meta *metav1.ObjectMeta) {
	if spec == nil {
		return
	}
	if len(extras.Volumes) > 0 {
		spec.Volumes = append(spec.Volumes, extras.Volumes...)
	}
	if len(extras.InitContainers) > 0 {
		spec.InitContainers = append(spec.InitContainers, extras.InitContainers...)
	}
	if len(extras.Containers) > 0 {
		spec.Containers = append(spec.Containers, extras.Containers...)
	}
	for i := range spec.Containers {
		if spec.Containers[i].Name != mainContainer {
			continue
		}
		if len(extras.VolumeMounts) > 0 {
			spec.Containers[i].VolumeMounts = append(spec.Containers[i].VolumeMounts, extras.VolumeMounts...)
		}
		if len(extras.Env) > 0 {
			spec.Containers[i].Env = append(spec.Containers[i].Env, extras.Env...)
		}
		break
	}
	if meta != nil {
		if meta.Annotations == nil {
			meta.Annotations = map[string]string{}
		}
		meta.Annotations[AnnotationPodExtrasFP] = podExtrasFingerprint(extras)
	}
}

func allPodExtrasFingerprint(h *cluster.Handle) string {
	if h == nil {
		return ""
	}
	fp := ""
	if v := podExtrasFingerprint(h.Plat.Storage.PodExtras); v != "" {
		fp += "stor=" + v + ";"
	}
	if v := podExtrasFingerprint(h.Plat.Router.PodExtras); v != "" {
		fp += "rtr=" + v + ";"
	}
	return fp
}
