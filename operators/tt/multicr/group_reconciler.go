package multicr

import (
	"context"
	"fmt"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/log"

	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
	"tarantool-operator/pkg/sdk/k8sbuild"
	sdknaming "tarantool-operator/pkg/sdk/naming"
)

// StorageGroupHooks parameterizes storage-like group → TtReplicaset sync.
type StorageGroupHooks struct {
	ClusterName     func(client.Object) string
	Replicasets     func(client.Object) int32
	Replicas        func(client.Object) int32
	ScaleDownPolicy func(client.Object) commonv1.ScaleDownPolicy
	ReplicasetSpec  func(group client.Object, rsName string) ttv2alpha1.TtReplicasetSpec
	PatchStatus     func(ctx context.Context, c client.Client, req ctrl.Request, group client.Object, ready int32) error
}

// RouterGroupHooks parameterizes router-like group → TtReplicaset sync.
type RouterGroupHooks struct {
	ClusterName    func(client.Object) string
	Replicas       func(client.Object) int32
	ReplicasetSpec func(group client.Object, rsName string) ttv2alpha1.TtReplicasetSpec
	PatchStatus    func(ctx context.Context, c client.Client, req ctrl.Request, group client.Object, ready int32) error
}

// ReconcileStorageGroup ensures TtReplicaset CRs for a storage group.
func ReconcileStorageGroup(
	ctx context.Context,
	c client.Client,
	scheme *runtime.Scheme,
	req ctrl.Request,
	group client.Object,
	labels Labels,
	hooks StorageGroupHooks,
) (ctrl.Result, error) {
	logger := log.FromContext(ctx)
	clusterName := strings.TrimSpace(hooks.ClusterName(group))
	if clusterName == "" {
		return ctrl.Result{}, fmt.Errorf("spec.clusterName is required")
	}
	var ttCluster ttv2alpha1.TtCluster
	if err := c.Get(ctx, types.NamespacedName{Namespace: group.GetNamespace(), Name: clusterName}, &ttCluster); err != nil {
		if apierrors.IsNotFound(err) {
			logger.Info("waiting for TtCluster")
			return ctrl.Result{Requeue: true}, nil
		}
		return ctrl.Result{}, err
	}

	groupName := group.GetName()
	policy := hooks.ScaleDownPolicy(group)
	existing, err := ReplicasetListCount(ctx, c, group.GetNamespace(), clusterName, groupName, labels)
	if err != nil {
		return ctrl.Result{}, err
	}
	want := EffectiveReplicasetCount(hooks.Replicasets(group), existing, policy)
	if policy == commonv1.ScaleDownPolicyForbid && int(hooks.Replicasets(group)) < existing {
		logger.Info(ForbidScaleDownMessage(int(hooks.Replicasets(group)), existing))
	}
	wantNames := make(map[string]struct{}, want)
	for i := 1; i <= want; i++ {
		name := sdknaming.ReplicasetName(groupName, i)
		wantNames[name] = struct{}{}
		spec := hooks.ReplicasetSpec(group, name)
		if err := ensureGroupReplicaset(ctx, c, scheme, &ttCluster, labels, name, groupName, spec); err != nil {
			return ctrl.Result{}, err
		}
	}
	if err := PruneReplicasets(ctx, c, group.GetNamespace(), clusterName, groupName, wantNames, policy, labels); err != nil {
		return ctrl.Result{}, err
	}
	return patchGroupStatus(ctx, c, req, group, labels, clusterName, groupName, hooks.PatchStatus)
}

// ReconcileRouterGroup ensures one-replica TtReplicaset CRs for a router group.
func ReconcileRouterGroup(
	ctx context.Context,
	c client.Client,
	scheme *runtime.Scheme,
	req ctrl.Request,
	group client.Object,
	labels Labels,
	hooks RouterGroupHooks,
) (ctrl.Result, error) {
	logger := log.FromContext(ctx)
	clusterName := strings.TrimSpace(hooks.ClusterName(group))
	if clusterName == "" {
		return ctrl.Result{}, fmt.Errorf("spec.clusterName is required")
	}
	var ttCluster ttv2alpha1.TtCluster
	if err := c.Get(ctx, types.NamespacedName{Namespace: group.GetNamespace(), Name: clusterName}, &ttCluster); err != nil {
		if apierrors.IsNotFound(err) {
			logger.Info("waiting for TtCluster")
			return ctrl.Result{Requeue: true}, nil
		}
		return ctrl.Result{}, err
	}

	groupName := group.GetName()
	want := int(hooks.Replicas(group))
	if want < 0 {
		want = 0
	}
	wantNames := make(map[string]struct{}, want)
	for i := 1; i <= want; i++ {
		name := sdknaming.ReplicasetName(groupName, i)
		wantNames[name] = struct{}{}
		spec := hooks.ReplicasetSpec(group, name)
		if err := ensureGroupReplicaset(ctx, c, scheme, &ttCluster, labels, name, groupName, spec); err != nil {
			return ctrl.Result{}, err
		}
	}
	if err := PruneReplicasets(ctx, c, group.GetNamespace(), clusterName, groupName, wantNames, commonv1.ScaleDownPolicyForce, labels); err != nil {
		return ctrl.Result{}, err
	}
	return patchGroupStatus(ctx, c, req, group, labels, clusterName, groupName, hooks.PatchStatus)
}

func patchGroupStatus(
	ctx context.Context,
	c client.Client,
	req ctrl.Request,
	group client.Object,
	labels Labels,
	clusterName, groupName string,
	patch func(context.Context, client.Client, ctrl.Request, client.Object, int32) error,
) (ctrl.Result, error) {
	if patch == nil {
		return ctrl.Result{Requeue: false}, nil
	}
	ready, err := SumReadyReplicas(ctx, c, group.GetNamespace(), clusterName, groupName, labels)
	if err != nil {
		return ctrl.Result{}, err
	}
	if err := patch(ctx, c, req, group, ready); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{Requeue: false}, nil
}

func ensureGroupReplicaset(
	ctx context.Context,
	c client.Client,
	scheme *runtime.Scheme,
	ttCluster *ttv2alpha1.TtCluster,
	labels Labels,
	name, group string,
	want ttv2alpha1.TtReplicasetSpec,
) error {
	rs := &ttv2alpha1.TtReplicaset{
		ObjectMeta: k8sbuild.ObjectMeta(name, ttCluster.Namespace, ClusterLabelMap(labels, want.ClusterName, group)),
	}
	_, err := controllerutil.CreateOrUpdate(ctx, c, rs, func() error {
		rs.Spec = want
		return controllerutil.SetControllerReference(ttCluster, rs, scheme)
	})
	if err != nil {
		return fmt.Errorf("ensure TtReplicaset %s: %w", name, err)
	}
	return nil
}
