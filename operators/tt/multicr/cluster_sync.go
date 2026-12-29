package multicr

import (
	"context"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
	sdkconfig "tarantool-operator/pkg/sdk/config"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload"
)

// MapTtClusterToProduct enqueues the product cluster with the same name/namespace as TtCluster.
func MapTtClusterToProduct(_ context.Context, obj client.Object) []reconcile.Request {
	tt, ok := obj.(*ttv2alpha1.TtCluster)
	if !ok || tt == nil {
		return nil
	}
	return []reconcile.Request{{NamespacedName: types.NamespacedName{
		Namespace: tt.Namespace,
		Name:      tt.Name,
	}}}
}

// ReconcileFinalizerWith is ReconcileFinalizer with a cleanup step. onDelete
// runs while the object is being deleted and still holds the finalizer. When it
// fails, the finalizer stays and the error is returned, so the next reconcile
// retries. A nil onDelete is skipped.
func ReconcileFinalizerWith(
	ctx context.Context,
	c client.Client,
	obj client.Object,
	finalizer string,
	onDelete func(context.Context) error,
) (bool, error) {
	if obj.GetDeletionTimestamp() != nil && !obj.GetDeletionTimestamp().IsZero() {
		return false, releaseFinalizer(ctx, c, obj, finalizer, onDelete)
	}
	if !controllerutil.ContainsFinalizer(obj, finalizer) {
		controllerutil.AddFinalizer(obj, finalizer)
		if err := c.Update(ctx, obj); err != nil {
			return false, err
		}
		return false, nil
	}
	return true, nil
}

// releaseFinalizer runs the cleanup and removes the finalizer of a deleting object.
func releaseFinalizer(ctx context.Context, c client.Client, obj client.Object, finalizer string, onDelete func(context.Context) error) error {
	if !controllerutil.ContainsFinalizer(obj, finalizer) {
		return nil
	}
	if onDelete != nil {
		if err := onDelete(ctx); err != nil {
			return err
		}
	}
	controllerutil.RemoveFinalizer(obj, finalizer)
	return c.Update(ctx, obj)
}

// ApplyPVCRetention applies the PVC retention policy of a product cluster that
// is being deleted. The policy comes from the pvc-retention annotation on obj
// and defaults to Retain. The PVCs carry the instance label of the TtCluster,
// which has the name of obj. The product operator calls this from its delete
// hook, because the SDK cannot take product types.
func ApplyPVCRetention(ctx context.Context, c client.Client, obj client.Object, ls sdktypes.LabelScheme) error {
	var plat sdktypes.PlatformSpec
	sdktypes.ApplyLifecycleAnnotations(&plat, obj.GetAnnotations())
	return workload.ApplyPVCRetentionOnDelete(ctx, c, obj, plat.PVCRetention, workload.RetentionLabels{
		AppNameKey:  ls.AppNameKey,
		AppNameVal:  ls.AppNameVal,
		InstanceKey: ls.InstanceKey,
		Instance:    obj.GetName(),
	})
}

// TtStatusFields is the platform status mirrored into product cluster CRs.
type TtStatusFields struct {
	Phase                    string
	Ready                    bool
	ConfigPublishFingerprint string
	Groups                   []commonv1.GroupStatus
	Replicasets              []commonv1.GroupReplicaStatus
	Conditions               []metav1.Condition
	Failure                  *commonv1.FailureStatus
}

// MirrorTtClusterStatus copies aggregate status from TtCluster.
func MirrorTtClusterStatus(tt *ttv2alpha1.TtCluster) TtStatusFields {
	if tt == nil {
		return TtStatusFields{}
	}
	fp := tt.Status.ConfigPublishFingerprint
	if fp == "" && tt.Annotations != nil {
		fp = tt.Annotations[sdkconfig.AnnotationConfigPublished]
	}
	return TtStatusFields{
		Phase:                    tt.Status.Phase,
		Ready:                    tt.Status.Ready,
		ConfigPublishFingerprint: fp,
		Groups:                   tt.Status.Groups,
		Replicasets:              tt.Status.Replicasets,
		Conditions:               append([]metav1.Condition(nil), tt.Status.Conditions...),
		Failure:                  tt.Status.Failure.DeepCopy(),
	}
}

// GetTtCluster loads the platform cluster for a product cluster request.
func GetTtCluster(ctx context.Context, c client.Client, req ctrl.Request) (*ttv2alpha1.TtCluster, error) {
	var tt ttv2alpha1.TtCluster
	if err := c.Get(ctx, req.NamespacedName, &tt); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return &tt, nil
}
