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
)

// TarantoolRoutersReconciler syncs TarantoolRouters → TtReplicaset CRs (routers-NNN, replicas=1 each).
type TarantoolRoutersReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

// +kubebuilder:rbac:groups=tarantool.example.org,resources=tarantoolrouters,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=tarantool.example.org,resources=tarantoolrouters/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=tarantool.example.org,resources=ttreplicasets,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=tarantool.example.org,resources=ttclusters,verbs=get;list;watch

func (r *TarantoolRoutersReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var routers tarantoolv1alpha1.TarantoolRouters
	return multicr.ReconcileGroup(ctx, r.Client, r.Scheme, req, &routers, r.syncRouters)
}

func (r *TarantoolRoutersReconciler) syncRouters(
	ctx context.Context,
	c client.Client,
	scheme *runtime.Scheme,
	req ctrl.Request,
	routers *tarantoolv1alpha1.TarantoolRouters,
) (ctrl.Result, error) {
	return multicr.ReconcileRouterGroup(ctx, c, scheme, req, routers, multicr.PlatformLabels(), tdbRouterHooks)
}

func (r *TarantoolRoutersReconciler) SetupWithManager(_ context.Context, mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&tarantoolv1alpha1.TarantoolRouters{}).
		Watches(&ttv2alpha1.TtReplicaset{}, handler.EnqueueRequestsFromMapFunc(multicr.MapReplicasetToProductGroup(multicr.PlatformLabels()))).
		Complete(r)
}

var tdbRouterHooks = multicr.RouterGroupHooks{
	ClusterName: func(obj client.Object) string {
		routers, ok := multicr.ObjectAs[*tarantoolv1alpha1.TarantoolRouters](obj)
		if !ok {
			return ""
		}
		return routers.Spec.ClusterName
	},
	Replicas: func(obj client.Object) int32 {
		routers, ok := multicr.ObjectAs[*tarantoolv1alpha1.TarantoolRouters](obj)
		if !ok {
			return 0
		}
		return routers.Spec.Replicas
	},
	ReplicasetSpec: func(group client.Object, _ string) ttv2alpha1.TtReplicasetSpec {
		routers, ok := multicr.ObjectAs[*tarantoolv1alpha1.TarantoolRouters](group)
		if !ok {
			return ttv2alpha1.TtReplicasetSpec{}
		}
		return multicr.RouterReplicasetSpec(multicr.NewGroupReplicasetFields(
			routers.Spec.ClusterName,
			routers.Name,
			0,
			routers.Spec.Config,
			routers.Spec.InstanceConfigs,
			routers.Spec.PodTemplate,
		))
	},
	PatchStatus: patchTarantoolRoutersStatus,
}

func patchTarantoolRoutersStatus(ctx context.Context, c client.Client, req ctrl.Request, _ client.Object, ready int32) error {
	return retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		var cur tarantoolv1alpha1.TarantoolRouters
		if err := c.Get(ctx, req.NamespacedName, &cur); err != nil {
			return err
		}
		base := cur.DeepCopy()
		cur.Status.Replicas = cur.Spec.Replicas
		cur.Status.ReadyReplicas = ready
		return c.Status().Patch(ctx, &cur, client.MergeFrom(base))
	})
}
