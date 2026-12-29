package recovery

import (
	"context"
	"fmt"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"tarantool-operator/pkg/sdk/cluster"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload/meta"
)

const (
	podBounceCooldown         = 2 * time.Minute
	msgNoPVCReplaceAnnotation = "no pvc-replace annotation"
)

// Result of a recovery reconcile step.
type Result struct {
	Bounced    bool
	Replaced   bool
	InProgress bool
	Message    string
}

// ReconcilePodRecovery deletes Failed/NodeLost storage|router pods when PVC is usable.
func (r *Reconciler) ReconcilePodRecovery(ctx context.Context, h *cluster.Handle) (Result, error) {
	res := Result{}
	if !h.Plat.PodRecoveryEnabled {
		res.Message = "podRecovery disabled"
		return res, nil
	}
	bounced, bounceErr := recentlyBounced(h)
	if bounceErr != nil {
		if err := clearAnnotation(ctx, r.Client, h, meta.AnnotationPodBounceAt); err != nil {
			return res, fmt.Errorf("clear invalid %s: %w", meta.AnnotationPodBounceAt, bounceErr)
		}
		bounced = false
	}
	if bounced {
		res.Message = "pod bounce cooldown"
		return res, nil
	}

	unusable, err := r.ListUnusablePVCs(ctx, h)
	if err != nil {
		return res, err
	}
	unusableSet := map[string]struct{}{}
	for _, n := range unusable {
		unusableSet[n] = struct{}{}
	}

	ls := labelScheme(h)
	var pods corev1.PodList
	if err := r.Client.List(ctx, &pods, client.InNamespace(h.Namespace()), client.MatchingLabels{
		ls.InstanceKey: h.Instance(),
		ls.AppNameKey:  ls.AppNameVal,
	}); err != nil {
		return res, err
	}

	for i := range pods.Items {
		p := &pods.Items[i]
		role := p.Labels[meta.LabelRole]
		if role != meta.RoleStorage && role != meta.RoleRouter {
			continue
		}
		if !PodNeedsBounce(p) {
			continue
		}
		if role == meta.RoleStorage {
			dataPVC := "data-" + p.Name
			if _, bad := unusableSet[dataPVC]; bad {
				continue
			}
		}
		if err := r.Client.Delete(ctx, p); err != nil && !apierrors.IsNotFound(err) {
			return res, fmt.Errorf("bounce delete %s: %w", p.Name, err)
		}
		if err := patchBounceAt(ctx, r.Client, h); err != nil {
			return res, err
		}
		res.Bounced = true
		res.Message = fmt.Sprintf("deleted failed pod %s for recreate", p.Name)
		return res, nil
	}
	res.Message = "no failed pods to bounce"
	return res, nil
}

func PodNeedsBounce(p *corev1.Pod) bool {
	if p.DeletionTimestamp != nil {
		return false
	}
	switch p.Status.Phase {
	case corev1.PodFailed:
		return true
	case corev1.PodUnknown:
		return true
	}
	for _, cs := range p.Status.ContainerStatuses {
		if cs.State.Waiting != nil {
			switch cs.State.Waiting.Reason {
			case "CrashLoopBackOff", "CreateContainerError", "ImagePullBackOff", "ErrImagePull":
				if cs.RestartCount >= 3 {
					return true
				}
			}
		}
	}
	for _, c := range p.Status.Conditions {
		if c.Type == corev1.PodScheduled && c.Status == corev1.ConditionFalse &&
			strings.Contains(strings.ToLower(c.Reason), "node") {
			return true
		}
	}
	return false
}

func recentlyBounced(h *cluster.Handle) (bool, error) {
	anns := h.Object.GetAnnotations()
	if anns == nil {
		return false, nil
	}
	raw := anns[meta.AnnotationPodBounceAt]
	if raw == "" {
		return false, nil
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return false, fmt.Errorf("parse %s=%q: %w", meta.AnnotationPodBounceAt, raw, err)
	}
	return time.Since(t) < podBounceCooldown, nil
}

func patchBounceAt(ctx context.Context, c client.Client, h *cluster.Handle) error {
	return setAnnotation(ctx, c, h, meta.AnnotationPodBounceAt, time.Now().UTC().Format(time.RFC3339))
}

func clearAnnotation(ctx context.Context, c client.Client, h *cluster.Handle, key string) error {
	return cluster.RemoveHandleAnnotation(ctx, c, h, key)
}

func setAnnotation(ctx context.Context, c client.Client, h *cluster.Handle, key, value string) error {
	return cluster.PatchHandleAnnotation(ctx, c, h, key, value)
}

// ReconcilePVCReplace deletes an annotated PVC (+ owning storage pod) so ensure can recreate empty volume.
func (r *Reconciler) ReconcilePVCReplace(ctx context.Context, h *cluster.Handle) (Result, error) {
	res := Result{}
	anns := h.Object.GetAnnotations()
	if anns == nil {
		res.Message = msgNoPVCReplaceAnnotation
		return res, nil
	}
	pvcName := strings.TrimSpace(anns[meta.AnnotationPVCReplace])
	if pvcName == "" {
		res.Message = msgNoPVCReplaceAnnotation
		return res, nil
	}

	ls := labelScheme(h)
	var pods corev1.PodList
	if err := r.Client.List(ctx, &pods, client.InNamespace(h.Namespace()), client.MatchingLabels{
		ls.InstanceKey: h.Instance(),
		meta.LabelRole: meta.RoleStorage,
	}); err != nil {
		return res, err
	}
	for i := range pods.Items {
		p := &pods.Items[i]
		if podUsesPVC(p, pvcName) {
			if err := r.Client.Delete(ctx, p); err != nil && !apierrors.IsNotFound(err) {
				return res, fmt.Errorf("pvc-replace delete pod %s: %w", p.Name, err)
			}
			res.InProgress = true
			res.Message = fmt.Sprintf("deleted pod %s before pvc-replace", p.Name)
			return res, nil
		}
	}

	pvc := &corev1.PersistentVolumeClaim{}
	err := r.Client.Get(ctx, types.NamespacedName{Namespace: h.Namespace(), Name: pvcName}, pvc)
	if apierrors.IsNotFound(err) {
		if err := clearAnnotation(ctx, r.Client, h, meta.AnnotationPVCReplace); err != nil {
			return res, err
		}
		res.Replaced = true
		res.Message = fmt.Sprintf("pvc %s removed; annotation cleared", pvcName)
		return res, nil
	}
	if err != nil {
		return res, err
	}

	if pvc.Annotations != nil && pvc.Annotations[meta.AnnotationPVCUnusable] == "true" {
		base := pvc.DeepCopy()
		delete(pvc.Annotations, meta.AnnotationPVCUnusable)
		if err := r.Client.Patch(ctx, pvc, client.MergeFrom(base)); err != nil {
			return res, fmt.Errorf("pvc-replace clear unusable on %s: %w", pvcName, err)
		}
	}
	if err := r.Client.Delete(ctx, pvc); err != nil && !apierrors.IsNotFound(err) {
		return res, fmt.Errorf("pvc-replace delete %s: %w", pvcName, err)
	}
	res.InProgress = true
	res.Message = fmt.Sprintf("deleting pvc %s", pvcName)
	return res, nil
}

func podUsesPVC(p *corev1.Pod, pvcName string) bool {
	for _, v := range p.Spec.Volumes {
		if v.PersistentVolumeClaim != nil && v.PersistentVolumeClaim.ClaimName == pvcName {
			return true
		}
	}
	return false
}

// PVCUnusable reports Lost phase or AnnotationPVCUnusable.
func PVCUnusable(pvc *corev1.PersistentVolumeClaim) bool {
	if pvc.Annotations != nil && pvc.Annotations[meta.AnnotationPVCUnusable] == "true" {
		return true
	}
	return pvc.Status.Phase == corev1.ClaimLost
}

// ListUnusablePVCs returns names of this cluster's PVCs that are Lost or annotated unusable.
func (r *Reconciler) ListUnusablePVCs(ctx context.Context, h *cluster.Handle) ([]string, error) {
	ls := labelScheme(h)
	instance := h.Instance()
	var list corev1.PersistentVolumeClaimList
	if err := r.Client.List(ctx, &list, client.InNamespace(h.Namespace()), client.MatchingLabels{
		ls.AppNameKey:  ls.AppNameVal,
		ls.InstanceKey: instance,
	}); err != nil {
		return nil, err
	}
	var out []string
	for i := range list.Items {
		pvc := &list.Items[i]
		if !ownedByCluster(pvc, h) {
			continue
		}
		if PVCUnusable(pvc) {
			out = append(out, pvc.Name)
		}
	}
	return out, nil
}

// ownedByCluster reports whether a PVC from the cluster-scoped listing has a
// managing controller. Single-CR PVCs are controlled by the cluster object.
// Multi-CR PVCs are controlled by a child replicaset object, and the SDK
// cannot import that type, so any controller owner is accepted. PVCs without
// a controller are skipped.
//
// This check is not the safety boundary. The app and instance labels scope the
// listing, and the only consumer matches the result against the exact claim
// name "data-<pod>" of pods that this cluster lists. A foreign claim can only
// match if it is the claim one of our pods mounts.
func ownedByCluster(pvc *corev1.PersistentVolumeClaim, h *cluster.Handle) bool {
	return metav1.IsControlledBy(pvc, h.Object) || metav1.GetControllerOf(pvc) != nil
}

func labelScheme(h *cluster.Handle) sdktypes.LabelScheme {
	if h == nil || h.Labels.AppNameKey == "" {
		return meta.DefaultLabelScheme()
	}
	return h.Labels
}
