package controller

import (
	"context"

	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/util/retry"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"

	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	"tarantool-operator/operators/tt/multicr"
	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
)

// TarantoolStorageReconciler syncs TarantoolStorage → TtReplicaset CRs (storages-NNN).
type TarantoolStorageReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

// +kubebuilder:rbac:groups=tarantool.example.org,resources=tarantoolstorages,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=tarantool.example.org,resources=tarantoolstorages/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=tarantool.example.org,resources=tarantoolstorages/scale,verbs=get;update;patch
// +kubebuilder:rbac:groups=tarantool.example.org,resources=ttreplicasets,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=tarantool.example.org,resources=ttclusters,verbs=get;list;watch

func (r *TarantoolStorageReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var storage tarantoolv1alpha1.TarantoolStorage
	return multicr.ReconcileGroup(ctx, r.Client, r.Scheme, req, &storage, r.syncStorage)
}

func (r *TarantoolStorageReconciler) syncStorage(
	ctx context.Context,
	c client.Client,
	scheme *runtime.Scheme,
	req ctrl.Request,
	storage *tarantoolv1alpha1.TarantoolStorage,
) (ctrl.Result, error) {
	return multicr.ReconcileStorageGroup(ctx, c, scheme, req, storage, multicr.PlatformLabels(), tdbStorageHooks)
}

func (r *TarantoolStorageReconciler) SetupWithManager(_ context.Context, mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&tarantoolv1alpha1.TarantoolStorage{}).
		Watches(&ttv2alpha1.TtReplicaset{}, handler.EnqueueRequestsFromMapFunc(multicr.MapReplicasetToProductGroup(multicr.PlatformLabels()))).
		Complete(r)
}

var tdbStorageHooks = multicr.StorageGroupHooks{
	ClusterName: func(obj client.Object) string {
		storage, ok := multicr.ObjectAs[*tarantoolv1alpha1.TarantoolStorage](obj)
		if !ok {
			return ""
		}
		return storage.Spec.ClusterName
	},
	Replicasets: func(obj client.Object) int32 {
		storage, ok := multicr.ObjectAs[*tarantoolv1alpha1.TarantoolStorage](obj)
		if !ok {
			return 0
		}
		return storage.Spec.Replicasets
	},
	Replicas: func(obj client.Object) int32 {
		storage, ok := multicr.ObjectAs[*tarantoolv1alpha1.TarantoolStorage](obj)
		if !ok {
			return 0
		}
		return storage.Spec.Replicas
	},
	ScaleDownPolicy: func(obj client.Object) commonv1.ScaleDownPolicy {
		storage, ok := multicr.ObjectAs[*tarantoolv1alpha1.TarantoolStorage](obj)
		if !ok {
			return ""
		}
		return storage.Spec.ScaleDownPolicy
	},
	ReplicasetSpec: func(group client.Object, rsName string) ttv2alpha1.TtReplicasetSpec {
		storage, ok := multicr.ObjectAs[*tarantoolv1alpha1.TarantoolStorage](group)
		if !ok {
			return ttv2alpha1.TtReplicasetSpec{}
		}
		return multicr.StorageReplicasetSpec(multicr.NewGroupReplicasetFields(
			storage.Spec.ClusterName,
			storage.Name,
			storage.Spec.Replicas,
			storage.Spec.Config,
			storage.Spec.InstanceConfigs,
			storage.Spec.PodTemplate,
		), rsName, storage.Spec.ReplicasetConfigs)
	},
	PatchStatus: patchTarantoolStorageStatus,
}

func patchTarantoolStorageStatus(ctx context.Context, c client.Client, req ctrl.Request, _ client.Object, ready int32) error {
	return retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		var cur tarantoolv1alpha1.TarantoolStorage
		if err := c.Get(ctx, req.NamespacedName, &cur); err != nil {
			return err
		}
		base := cur.DeepCopy()
		cur.Status.Replicasets = cur.Spec.Replicasets
		cur.Status.Replicas = cur.Spec.Replicas
		cur.Status.ReadyReplicas = ready
		return c.Status().Patch(ctx, &cur, client.MergeFrom(base))
	})
}
