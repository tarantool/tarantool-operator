package controller

import (
	"context"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/util/retry"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"

	tarantooladapt "tarantool-operator/operators/tarantool/adapt"
	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
	tarantoolsync "tarantool-operator/operators/tarantool/internal/sync"
	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	"tarantool-operator/operators/tt/multicr"
	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
	"tarantool-operator/pkg/sdk/k8sbuild"
	"tarantool-operator/pkg/sdk/platform"
)

const tarantoolClusterFinalizer = "tarantool.example.org/tarantoolcluster-finalizer"

// TarantoolClusterReconciler syncs TarantoolCluster → TtCluster and mirrors platform status.
type TarantoolClusterReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

// +kubebuilder:rbac:groups=tarantool.example.org,resources=tarantoolclusters,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=tarantool.example.org,resources=tarantoolclusters/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=tarantool.example.org,resources=tarantoolclusters/finalizers,verbs=update
// +kubebuilder:rbac:groups=tarantool.example.org,resources=tarantoolstorages,verbs=get;update;patch
// +kubebuilder:rbac:groups=tarantool.example.org,resources=tarantoolrouters,verbs=get;update;patch
// +kubebuilder:rbac:groups=tarantool.example.org,resources=ttclusters,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=tarantool.example.org,resources=ttclusters/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=tarantool.example.org,resources=ttreplicasets,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=pods;services;persistentvolumeclaims;configmaps;events,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch;create;update;patch
// +kubebuilder:rbac:groups=batch,resources=jobs;cronjobs,verbs=get;list;watch;create;update;patch;delete

func (r *TarantoolClusterReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx).WithValues("tarantoolcluster", req.NamespacedName)

	var tdb tarantoolv1alpha1.TarantoolCluster
	if err := r.Get(ctx, req.NamespacedName, &tdb); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	retain := func(ctx context.Context) error { return r.applyPVCRetention(ctx, &tdb) }
	if proceed, err := multicr.ReconcileFinalizerWith(ctx, r.Client, &tdb, tarantoolClusterFinalizer, retain); err != nil || !proceed {
		return ctrl.Result{}, err
	}

	if err := r.ensureTtCluster(ctx, &tdb); err != nil {
		logger.Error(err, "ensure TtCluster")
		_ = r.patchTarantoolClusterStatus(ctx, req, func(st *tarantoolv1alpha1.TarantoolClusterStatus) {
			st.Phase = "Failed"
			st.Ready = false
		})
		return ctrl.Result{}, err
	}

	if tarantoolv1alpha1.IsReconciliationDisabled(&tdb) {
		logger.Info("reconciliation paused by annotation", "annotation", platform.AnnReconciliationLoop)
		return ctrl.Result{}, r.patchTarantoolClusterStatus(ctx, req, func(st *tarantoolv1alpha1.TarantoolClusterStatus) {
			st.Phase = tarantoolv1alpha1.PhaseReconcilePaused
			st.Ready = false
		})
	}

	if err := tarantoolsync.ProductGroupsFromConfig(ctx, r.Client, &tdb); err != nil {
		logger.Error(err, "sync topology from config")
		return ctrl.Result{}, err
	}

	if err := r.syncStatusFromTt(ctx, req); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, nil
}

// applyPVCRetention runs before the finalizer is removed.
func (r *TarantoolClusterReconciler) applyPVCRetention(ctx context.Context, tdb *tarantoolv1alpha1.TarantoolCluster) error {
	return multicr.ApplyPVCRetention(ctx, r.Client, tdb, tarantooladapt.LabelScheme())
}

func (r *TarantoolClusterReconciler) ensureTtCluster(ctx context.Context, tdb *tarantoolv1alpha1.TarantoolCluster) error {
	tt := &ttv2alpha1.TtCluster{
		ObjectMeta: k8sbuild.ObjectMeta(tdb.Name, tdb.Namespace, tarantoolsync.ClusterLabel(tdb.Name)),
	}
	delivery := commonv1.ConfigDeliverySpec{Type: "file"}
	wantSpec := ttv2alpha1.TtClusterSpec{
		CredentialsSecret: tdb.Spec.CredentialsSecret,
		ConfigDelivery:    delivery,
		Config:            tdb.Spec.Config,
	}
	_, err := controllerutil.CreateOrUpdate(ctx, r.Client, tt, func() error {
		if tt.Labels == nil {
			tt.Labels = map[string]string{}
		}
		tt.Labels[tarantoolsync.LabelClusterName] = tdb.Name
		if tt.Annotations == nil {
			tt.Annotations = map[string]string{}
		}
		tt.Annotations[tarantooladapt.AnnotationProduct] = tarantooladapt.ProductTarantool
		// The platform controllers see only the TtCluster, so the pause switch is mirrored onto it.
		if platform.ReconciliationPaused(tdb.Annotations) {
			tt.Annotations[platform.AnnReconciliationLoop] = platform.ReconciliationDisabled
		} else {
			delete(tt.Annotations, platform.AnnReconciliationLoop)
		}
		tt.Spec = wantSpec
		return controllerutil.SetControllerReference(tdb, tt, r.Scheme)
	})
	if err != nil {
		return fmt.Errorf("ensure TtCluster %s/%s: %w", tdb.Namespace, tdb.Name, err)
	}
	return nil
}

func (r *TarantoolClusterReconciler) syncStatusFromTt(ctx context.Context, req ctrl.Request) error {
	tt, err := multicr.GetTtCluster(ctx, r.Client, req)
	if err != nil || tt == nil {
		return err
	}
	mirrored := multicr.MirrorTtClusterStatus(tt)
	return r.patchTarantoolClusterStatus(ctx, req, func(st *tarantoolv1alpha1.TarantoolClusterStatus) {
		st.Phase = mirrored.Phase
		st.Ready = mirrored.Ready
		st.ConfigPublishFingerprint = mirrored.ConfigPublishFingerprint
		st.Groups = mirrored.Groups
		st.Replicasets = mirrored.Replicasets
		st.Failure = mirrored.Failure
		platform.CopyConditions(&st.Conditions, mirrored.Conditions)
	})
}

func (r *TarantoolClusterReconciler) patchTarantoolClusterStatus(
	ctx context.Context,
	req ctrl.Request,
	mutate func(*tarantoolv1alpha1.TarantoolClusterStatus),
) error {
	return retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		var cur tarantoolv1alpha1.TarantoolCluster
		if err := r.Get(ctx, req.NamespacedName, &cur); err != nil {
			return err
		}
		base := cur.DeepCopy()
		mutate(&cur.Status)
		return r.Status().Patch(ctx, &cur, client.MergeFrom(base))
	})
}

func (r *TarantoolClusterReconciler) SetupWithManager(_ context.Context, mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&tarantoolv1alpha1.TarantoolCluster{}).
		Owns(&ttv2alpha1.TtCluster{}).
		Watches(&ttv2alpha1.TtCluster{}, handler.EnqueueRequestsFromMapFunc(multicr.MapTtClusterToProduct)).
		Complete(r)
}
