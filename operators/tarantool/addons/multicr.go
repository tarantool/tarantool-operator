package addons

import (
	"context"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
	"tarantool-operator/operators/tarantool/extrepl"
	"tarantool-operator/operators/tarantool/spaces"
	"tarantool-operator/pkg/sdk/cluster"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

const requeueNotReady = 15 * time.Second

// MultiCR reconciles spaces and externalReplication for multi-CR TarantoolCluster + TtCluster pipeline.
type MultiCR struct {
	Client    client.Client
	Scheme    *runtime.Scheme
	JobsImage string
	Handle    *cluster.Handle
	Product   *tarantoolv1alpha1.TarantoolCluster
}

var _ sdktypes.AddonReconciler = (*MultiCR)(nil)

// ReconcileAddons applies spaces then extrepl Jobs for the current reconcile handle.
func (a *MultiCR) ReconcileAddons(ctx context.Context, obj sdktypes.ClusterObject, plat sdktypes.PlatformSpec) (ctrl.Result, error) {
	if a == nil || a.Client == nil || a.Handle == nil || a.Product == nil {
		return ctrl.Result{}, nil
	}
	image := a.resolveJobsImage(plat)

	if res, err := a.reconcileSpaces(ctx, image); err != nil || !res.IsZero() {
		return res, err
	}
	return a.reconcileExtRepl(ctx, obj, image)
}

func (a *MultiCR) resolveJobsImage(plat sdktypes.PlatformSpec) string {
	image := strings.TrimSpace(a.JobsImage)
	if image == "" {
		image = strings.TrimSpace(plat.Images.Jobs)
	}
	if image == "" {
		image = strings.TrimSpace(a.Product.Spec.JobsImage)
	}
	return image
}

func (a *MultiCR) reconcileSpaces(ctx context.Context, image string) (ctrl.Result, error) {
	spRes, err := (&spaces.Manager{Client: a.Client, Scheme: a.Scheme}).ReconcileWithHandle(
		ctx, a.Handle, a.Product.Spec.Spaces, a.Product.Status.SpacesFingerprint, image,
	)
	if err != nil {
		return ctrl.Result{}, err
	}
	if spRes.InProgress {
		return ctrl.Result{RequeueAfter: requeueNotReady}, nil
	}
	if spRes.Applied && spRes.Fingerprint != "" && a.Product.Status.SpacesFingerprint != spRes.Fingerprint {
		if err := a.patchProductStatus(ctx, func(c *tarantoolv1alpha1.TarantoolCluster) {
			c.Status.SpacesFingerprint = spRes.Fingerprint
		}); err != nil {
			return ctrl.Result{}, err
		}
	}
	return ctrl.Result{}, nil
}

func (a *MultiCR) reconcileExtRepl(ctx context.Context, obj sdktypes.ClusterObject, image string) (ctrl.Result, error) {
	extRes, err := (&extrepl.Manager{Client: a.Client, Scheme: a.Scheme}).ReconcileWithHandle(
		ctx, a.Handle, a.Product.Spec.ExternalReplication, obj.GetAnnotations(), image,
	)
	if err != nil {
		return ctrl.Result{}, err
	}
	if extRes.InProgress {
		return ctrl.Result{RequeueAfter: requeueNotReady}, nil
	}
	if extRes.Ready && extRes.Fingerprint != "" {
		if err := extrepl.AnnotateDoneObject(ctx, a.Client, obj, extRes.Fingerprint); err != nil {
			return ctrl.Result{}, err
		}
	}
	ready := extReplReadyFromSpec(a.Product.Spec.ExternalReplication, extRes.Ready)
	if a.Product.Status.ExternalReplicationReady != ready {
		if err := a.patchProductStatus(ctx, func(c *tarantoolv1alpha1.TarantoolCluster) {
			c.Status.ExternalReplicationReady = ready
		}); err != nil {
			return ctrl.Result{}, err
		}
	}
	return ctrl.Result{}, nil
}

func (a *MultiCR) patchProductStatus(ctx context.Context, mutate func(*tarantoolv1alpha1.TarantoolCluster)) error {
	return retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		var latest tarantoolv1alpha1.TarantoolCluster
		if err := a.Client.Get(ctx, types.NamespacedName{
			Namespace: a.Product.Namespace,
			Name:      a.Product.Name,
		}, &latest); err != nil {
			return err
		}
		base := latest.DeepCopy()
		mutate(&latest)
		if err := a.Client.Status().Patch(ctx, &latest, client.MergeFrom(base)); err != nil {
			return err
		}
		*a.Product = latest
		return nil
	})
}
