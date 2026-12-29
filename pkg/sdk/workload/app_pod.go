package workload

import (
	"context"

	"tarantool-operator/pkg/sdk/cluster"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
)

const (
	recreateReasonCentralConfig      = "central-config"
	recreateReasonTrustBundle        = "trust-bundle"
	recreateReasonPodSecurityContext = "podSecurityContext"
	recreateReasonResources          = "resources"
	recreateReasonServerTLS          = "server-tls"
	recreateReasonPodTemplate        = "pod-template"
)

// lookupAppPod returns the existing storage/router pod, or nil if missing / just deleted
// for recreate (central-config env, trust-bundle, resources, or headless DNS identity drift).
// cached may be a pod from listRolePods (avoids per-replica Get). Empty wantTrust fetches once.
func (r *Reconciler) lookupAppPod(
	ctx context.Context,
	h *cluster.Handle,
	name, hostname, subdomain string,
	cached *corev1.Pod,
	wantTrust string,
	wantSC *corev1.PodSecurityContext,
	allowDelete func() bool,
) (*corev1.Pod, error) {
	var existing *corev1.Pod
	if cached != nil {
		existing = cached
	} else {
		key := types.NamespacedName{Namespace: h.Namespace(), Name: name}
		got := &corev1.Pod{}
		if err := r.Client.Get(ctx, key, got); err != nil {
			if apierrors.IsNotFound(err) {
				return nil, nil
			}
			return nil, err
		}
		existing = got
	}
	if wantTrust == "" {
		var err error
		wantTrust, err = TrustBundleFingerprint(ctx, r.Client, h)
		if err != nil {
			return nil, err
		}
	}
	wantRes := storageResources(h)
	if existing.Labels[LabelRole] == RoleRouter {
		wantRes = routerResources(h)
	}
	reason := appPodRecreateReason(existing, h, wantTrust, hostname, subdomain, wantRes, wantSC, r.DefaultInstanceManagerImage)
	if reason != "" {
		if !allowDelete() {
			// Budget exhausted: keep the old pod; next reconcile continues the roll.
			return existing, nil
		}
		return nil, deletePodForRecreate(ctx, r.Client, existing, reason)
	}
	return existing, nil
}

// serverTLSSecretNeedsRecreate is true when the pod mounts a different server
// TLS Secret than the cluster names now, or mounts one while TLS is disabled.
// A pod without the volume is not judged here. Deleting it before the Secret
// exists would leave the replicaset with no pod and no way to create one.
func serverTLSSecretNeedsRecreate(pod *corev1.Pod, h *cluster.Handle) bool {
	for i := range pod.Spec.Volumes {
		v := &pod.Spec.Volumes[i]
		if v.Name == tlsVolumeName && v.Secret != nil {
			return !h.Plat.TLS.Enabled || v.Secret.SecretName != ServerTLSSecretName(h)
		}
	}
	return false
}

// appPodRecreateReason returns a non-empty recreate reason, or "" if the pod may stay.
func appPodRecreateReason(
	existing *corev1.Pod,
	h *cluster.Handle,
	wantTrust, hostname, subdomain string,
	wantRes corev1.ResourceRequirements,
	wantSC *corev1.PodSecurityContext,
	imDefault string,
) string {
	needDNS := existing.Spec.Hostname != hostname || existing.Spec.Subdomain != subdomain
	switch {
	case appPodNeedsCentralConfigRecreate(existing, h):
		return recreateReasonCentralConfig
	case serverTLSSecretNeedsRecreate(existing, h):
		return recreateReasonServerTLS
	case trustBundlePodNeedsRecreate(existing, wantTrust, TrustBundleAutoReload(h)):
		return recreateReasonTrustBundle
	case instanceManagerPodNeedsRecreate(existing, imDefault):
		return "instance-manager"
	case podSecurityContextNeedsRecreate(existing, wantSC):
		return recreateReasonPodSecurityContext
	case containerResourcesNeedRecreate(existing, containerNameTarantool, wantRes):
		return recreateReasonResources
	case podExtrasNeedRecreate(existing, roleExtras(h, existing.Labels[LabelRole])):
		return "pod-extras"
	case needDNS:
		return "dns"
	}
	return ""
}
