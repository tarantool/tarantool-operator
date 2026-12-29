package workload

import (
	"context"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/platform"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// AnnotationInstanceWorkloadsFP stamps the h workloads fingerprint on a pod
// after it was created/synced to that digest. Used to skip ensure work for already-current pods.
const AnnotationInstanceWorkloadsFP = platform.AnnInstanceWorkloadsFP

// DefaultMaxPodDeletesPerReconcile limits Spec-driven pod recreates (delete) per ReconcileAll.
// Creates (scale-up) are not budgeted.
const DefaultMaxPodDeletesPerReconcile = 1

// BeginWorkloadsPass resets per-reconcile mutation accounting before ReconcileAll.
func (r *Reconciler) BeginWorkloadsPass() {
	r.mutateMu.Lock()
	defer r.mutateMu.Unlock()
	r.podDeletes = 0
	r.WorkloadsIncomplete = false
}

// allowPodDelete returns false when the recreate budget is exhausted (caller must leave the pod).
func (r *Reconciler) allowPodDelete() bool {
	r.mutateMu.Lock()
	defer r.mutateMu.Unlock()
	limit := r.MaxPodDeletesPerReconcile
	if limit <= 0 {
		limit = DefaultMaxPodDeletesPerReconcile
	}
	if r.podDeletes >= limit {
		r.WorkloadsIncomplete = true
		return false
	}
	r.podDeletes++
	return true
}

// markWorkloadsIncomplete records that a recreate was deferred.
func (r *Reconciler) markWorkloadsIncomplete() {
	r.mutateMu.Lock()
	defer r.mutateMu.Unlock()
	r.WorkloadsIncomplete = true
}

func (r *Reconciler) IsWorkloadsIncomplete() bool {
	r.mutateMu.Lock()
	defer r.mutateMu.Unlock()
	return r.WorkloadsIncomplete
}

func instanceWorkloadsMatch(pod *corev1.Pod, wantFP string) bool {
	if pod == nil || wantFP == "" || pod.Annotations == nil {
		return false
	}
	return pod.Annotations[AnnotationInstanceWorkloadsFP] == wantFP
}

func applyInstanceWorkloadsFP(pod *corev1.Pod, fp string) {
	if pod == nil || fp == "" {
		return
	}
	if pod.Annotations == nil {
		pod.Annotations = map[string]string{}
	}
	pod.Annotations[AnnotationInstanceWorkloadsFP] = fp
}

func (r *Reconciler) syncInstanceWorkloadsFP(ctx context.Context, pod *corev1.Pod, fp string) error {
	if pod == nil || fp == "" {
		return nil
	}
	if pod.Annotations != nil && pod.Annotations[AnnotationInstanceWorkloadsFP] == fp {
		return nil
	}
	base := pod.DeepCopy()
	if pod.Annotations == nil {
		pod.Annotations = map[string]string{}
	}
	pod.Annotations[AnnotationInstanceWorkloadsFP] = fp
	return r.Client.Patch(ctx, pod, client.MergeFrom(base))
}

// wantWorkloadsFP is the digest stamped on pods for this reconcile.
func (r *Reconciler) wantWorkloadsFP(h *cluster.Handle) string {
	return WorkloadsFingerprint(h, r.DefaultInstanceManagerImage)
}
