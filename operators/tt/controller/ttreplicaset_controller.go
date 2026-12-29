package controller

import (
	"context"
	"fmt"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	"tarantool-operator/operators/tt/multicr"
	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/metrics"
	"tarantool-operator/pkg/sdk/platform"
	"tarantool-operator/pkg/sdk/workload"
	"tarantool-operator/pkg/sdk/workload/meta"
)

const conditionTypeReady = "Ready"

// TtReplicasetReconciler ensures Pods/PVCs for one replicaset and reports readiness.
type TtReplicasetReconciler struct {
	client.Client
	Scheme                      *runtime.Scheme
	DefaultInstanceManagerImage string
	ManagedProduct              string
	Wiring                      ReplicasetWiring
}

// +kubebuilder:rbac:groups=tarantool.example.org,resources=ttreplicasets,verbs=get;list;watch;update;patch
// +kubebuilder:rbac:groups=tarantool.example.org,resources=ttreplicasets/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=tarantool.example.org,resources=ttclusters,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=pods;services;persistentvolumeclaims,verbs=get;list;watch;create;update;patch;delete

// +kubebuilder:rbac:groups=tarantool.example.org,resources=ttreplicasets/finalizers,verbs=update

func (r *TtReplicasetReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var rs ttv2alpha1.TtReplicaset
	if gerr := r.Get(ctx, req.NamespacedName, &rs); gerr != nil {
		if apierrors.IsNotFound(gerr) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, gerr
	}
	start := time.Now()
	res, err := r.reconcileLoaded(ctx, req, &rs)
	metrics.ObserveReconcile("replicaset", metrics.ResultOf(res, err), time.Since(start))
	return res, err
}

func (r *TtReplicasetReconciler) reconcileLoaded(ctx context.Context, req ctrl.Request, rs *ttv2alpha1.TtReplicaset) (ctrl.Result, error) {
	logger := log.FromContext(ctx).WithValues("ttreplicaset", req.NamespacedName)

	if !rs.DeletionTimestamp.IsZero() {
		return r.reconcileDelete(ctx, rs)
	}

	gates, err := r.clusterGates(ctx, rs)
	if err != nil {
		return ctrl.Result{}, err
	}
	if gates.paused {
		logger.Info("cluster reconciliation paused, skipping workloads")
		return ctrl.Result{}, nil
	}
	if gates.restoring && RoleForGroup(rs.Spec.Group) == meta.RoleStorage {
		// The restore deleted these pods on purpose and its Jobs need the volumes.
		logger.Info("a restore holds the storage, creating no pod", "replicaset", rs.Name)
		return ctrl.Result{}, nil
	}

	h, role, persist, err := r.buildWorkloadContext(ctx, rs)
	if err != nil {
		return ctrl.Result{}, err
	}
	if h == nil {
		logger.Info("waiting for parent TtCluster")
		return ctrl.Result{Requeue: true}, nil
	}

	overlay := podTemplateOverlay(rs)
	wr := &workload.Reconciler{
		Client:                      r.Client,
		Scheme:                      r.Scheme,
		DefaultInstanceManagerImage: r.DefaultInstanceManagerImage,
	}
	rsEnsurer := &workload.ReplicasetEnsurer{Reconciler: wr}
	if err := rsEnsurer.Reconcile(ctx, workload.ReplicasetWorkload{
		Cluster:     h,
		Owner:       rs,
		Name:        rs.Name,
		Group:       rs.Spec.Group,
		Replicas:    rs.Spec.Replicas,
		Role:        role,
		Overlay:     overlay,
		Persistence: persist,
	}); err != nil {
		return ctrl.Result{}, err
	}

	ready, err := r.countReadyPods(ctx, rs, role)
	if err != nil {
		return ctrl.Result{}, err
	}
	if err := r.patchStatus(ctx, req, ready, rs.Spec.Replicas); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, nil
}

func (r *TtReplicasetReconciler) reconcileDelete(ctx context.Context, rs *ttv2alpha1.TtReplicaset) (ctrl.Result, error) {
	if RoleForGroup(rs.Spec.Group) != meta.RoleStorage {
		return ctrl.Result{}, nil
	}
	if !controllerutil.ContainsFinalizer(rs, platform.FinalizerDrainBuckets) {
		base := rs.DeepCopy()
		controllerutil.AddFinalizer(rs, platform.FinalizerDrainBuckets)
		if err := r.Patch(ctx, rs, client.MergeFrom(base)); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{Requeue: true}, nil
	}
	if err := multicr.DrainReplicaset(ctx, r.Client, rs); err != nil {
		return ctrl.Result{}, err
	}
	var cur ttv2alpha1.TtReplicaset
	if err := r.Get(ctx, client.ObjectKeyFromObject(rs), &cur); err != nil {
		return ctrl.Result{}, err
	}
	if cur.Annotations == nil || cur.Annotations[platform.AnnDraining] != "true" {
		return ctrl.Result{RequeueAfter: 15 * time.Second}, nil
	}
	h, _, _, err := r.buildWorkloadContext(ctx, &cur)
	if err != nil || h == nil {
		return ctrl.Result{RequeueAfter: 15 * time.Second}, err
	}
	drained, msg, err := multicr.ShardDrained(ctx, r.Client, h, &cur)
	if err != nil {
		_ = r.patchDrainCondition(ctx, client.ObjectKeyFromObject(&cur), false, "ProbeFailed", err.Error())
		return ctrl.Result{}, err
	}
	if !drained {
		log.FromContext(ctx).Info("waiting for vshard bucket drain", "message", msg, "replicaset", cur.Name)
		_ = r.patchDrainCondition(ctx, client.ObjectKeyFromObject(&cur), false, "Draining", msg)
		return ctrl.Result{RequeueAfter: 15 * time.Second}, nil
	}
	_ = r.patchDrainCondition(ctx, client.ObjectKeyFromObject(&cur), true, "Drained", msg)
	base := cur.DeepCopy()
	controllerutil.RemoveFinalizer(&cur, platform.FinalizerDrainBuckets)
	if err := r.Patch(ctx, &cur, client.MergeFrom(base)); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, nil
}

// clusterGates are the annotations on the parent TtCluster that stop a replicaset.
type clusterGates struct {
	paused    bool
	restoring bool
}

// clusterGates reads the pause and restore annotations of the parent TtCluster.
// The platform controllers see only the TtCluster, so product switches are
// mirrored onto it.
func (r *TtReplicasetReconciler) clusterGates(ctx context.Context, rs *ttv2alpha1.TtReplicaset) (clusterGates, error) {
	var clusterCR ttv2alpha1.TtCluster
	if err := r.Get(ctx, types.NamespacedName{Namespace: rs.Namespace, Name: rs.Spec.ClusterName}, &clusterCR); err != nil {
		if apierrors.IsNotFound(err) {
			return clusterGates{}, nil
		}
		return clusterGates{}, err
	}
	return clusterGates{
		paused:    platform.ReconciliationPaused(clusterCR.Annotations),
		restoring: platform.RestoreInProgress(clusterCR.Annotations),
	}, nil
}

func (r *TtReplicasetReconciler) buildWorkloadContext(
	ctx context.Context,
	rs *ttv2alpha1.TtReplicaset,
) (*cluster.Handle, string, workload.ReplicasetPersistence, error) {
	if r.Wiring.Build == nil {
		return nil, "", workload.ReplicasetPersistence{}, fmt.Errorf("TtReplicasetReconciler.Wiring.Build is required")
	}
	var clusterCR ttv2alpha1.TtCluster
	if err := r.Get(ctx, types.NamespacedName{Namespace: rs.Namespace, Name: rs.Spec.ClusterName}, &clusterCR); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, "", workload.ReplicasetPersistence{}, nil
		}
		return nil, "", workload.ReplicasetPersistence{}, err
	}
	if r.ManagedProduct != "" && !clusterManagedBy(&clusterCR, r.ManagedProduct) {
		return nil, "", workload.ReplicasetPersistence{}, nil
	}
	return r.Wiring.Build(ctx, r.Client, &clusterCR, rs)
}

func podTemplateOverlay(rs *ttv2alpha1.TtReplicaset) *corev1.PodTemplateSpec {
	if rs == nil || rs.Spec.PodTemplate == nil {
		return nil
	}
	pt := rs.Spec.PodTemplate.PodTemplateSpec
	return &pt
}

func (r *TtReplicasetReconciler) countReadyPods(ctx context.Context, rs *ttv2alpha1.TtReplicaset, role string) (int32, error) {
	var pods corev1.PodList
	labels := client.MatchingLabels{
		meta.InstanceKey: rs.Spec.ClusterName,
		meta.LabelRole:   role,
		meta.LabelShard:  rs.Name,
	}
	if err := r.List(ctx, &pods, client.InNamespace(rs.Namespace), labels); err != nil {
		return 0, err
	}
	var ready int32
	for i := range pods.Items {
		p := &pods.Items[i]
		if p.Status.Phase == corev1.PodRunning {
			for _, cond := range p.Status.Conditions {
				if cond.Type == corev1.PodReady && cond.Status == corev1.ConditionTrue {
					ready++
					break
				}
			}
		}
	}
	return ready, nil
}

func (r *TtReplicasetReconciler) patchStatus(ctx context.Context, req ctrl.Request, ready, desired int32) error {
	return retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		var cur ttv2alpha1.TtReplicaset
		if err := r.Get(ctx, req.NamespacedName, &cur); err != nil {
			return err
		}
		base := cur.DeepCopy()
		cur.Status.Replicas = desired
		cur.Status.ReadyReplicas = ready
		setRsReadyCondition(&cur.Status, ready, desired)
		return r.Status().Patch(ctx, &cur, client.MergeFrom(base))
	})
}

func (r *TtReplicasetReconciler) patchDrainCondition(ctx context.Context, key types.NamespacedName, drained bool, reason, msg string) error {
	return retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		var cur ttv2alpha1.TtReplicaset
		if err := r.Get(ctx, key, &cur); err != nil {
			return err
		}
		base := cur.DeepCopy()
		setRsDrainCondition(&cur.Status, drained, reason, msg)
		return r.Status().Patch(ctx, &cur, client.MergeFrom(base))
	})
}

func setRsDrainCondition(st *ttv2alpha1.TtReplicasetStatus, drained bool, reason, msg string) {
	cond := metav1.Condition{
		Type:               multicr.ConditionDrained,
		LastTransitionTime: metav1.Now(),
	}
	if drained {
		cond.Status = metav1.ConditionTrue
	} else {
		cond.Status = metav1.ConditionFalse
	}
	cond.Reason = reason
	cond.Message = msg
	for i := range st.Conditions {
		if st.Conditions[i].Type == multicr.ConditionDrained {
			st.Conditions[i] = cond
			return
		}
	}
	st.Conditions = append(st.Conditions, cond)
}

func setRsReadyCondition(st *ttv2alpha1.TtReplicasetStatus, ready, desired int32) {
	cond := metav1.Condition{
		Type:               conditionTypeReady,
		LastTransitionTime: metav1.Now(),
	}
	if desired > 0 && ready >= desired {
		cond.Status = metav1.ConditionTrue
		cond.Reason = "PodsReady"
		cond.Message = "all replicas ready"
	} else {
		cond.Status = metav1.ConditionFalse
		cond.Reason = "PodsNotReady"
		cond.Message = "waiting for pods"
	}
	for i := range st.Conditions {
		if st.Conditions[i].Type == conditionTypeReady {
			st.Conditions[i] = cond
			return
		}
	}
	st.Conditions = append(st.Conditions, cond)
}

func (r *TtReplicasetReconciler) SetupWithManager(_ context.Context, mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&ttv2alpha1.TtReplicaset{}).
		Watches(&corev1.Pod{}, handler.EnqueueRequestsFromMapFunc(r.mapPodToReplicaset)).
		Watches(&ttv2alpha1.TtCluster{}, handler.EnqueueRequestsFromMapFunc(r.mapClusterToReplicasets),
			builder.WithPredicates(pauseChanged())).
		Complete(r)
}

// pauseChanged passes only TtCluster updates that flip the pause or the restore annotation, so
// status churn on the cluster does not requeue every replicaset.
func pauseChanged() predicate.Predicate {
	return predicate.Funcs{
		CreateFunc:  func(event.CreateEvent) bool { return false },
		DeleteFunc:  func(event.DeleteEvent) bool { return false },
		GenericFunc: func(event.GenericEvent) bool { return false },
		UpdateFunc: func(e event.UpdateEvent) bool {
			if e.ObjectOld == nil || e.ObjectNew == nil {
				return false
			}
			oldA, newA := e.ObjectOld.GetAnnotations(), e.ObjectNew.GetAnnotations()
			return platform.ReconciliationPaused(oldA) != platform.ReconciliationPaused(newA) ||
				platform.RestoreInProgress(oldA) != platform.RestoreInProgress(newA)
		},
	}
}

// mapClusterToReplicasets requeues the replicasets of a cluster, so that they
// resume when the pause annotation is removed.
func (r *TtReplicasetReconciler) mapClusterToReplicasets(ctx context.Context, obj client.Object) []reconcile.Request {
	var list ttv2alpha1.TtReplicasetList
	if err := r.List(ctx, &list, client.InNamespace(obj.GetNamespace()), client.MatchingFields{
		ttClusterIndexName: obj.GetName(),
	}); err != nil {
		log.FromContext(ctx).Error(err, "list replicasets of cluster", "cluster", obj.GetName())
		return nil
	}
	out := make([]reconcile.Request, 0, len(list.Items))
	for i := range list.Items {
		out = append(out, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(&list.Items[i])})
	}
	return out
}

func (r *TtReplicasetReconciler) mapPodToReplicaset(_ context.Context, obj client.Object) []reconcile.Request {
	pod, ok := obj.(*corev1.Pod)
	if !ok {
		return nil
	}
	shard := pod.Labels[meta.LabelShard]
	if shard == "" {
		return nil
	}
	return []reconcile.Request{{NamespacedName: types.NamespacedName{
		Namespace: pod.Namespace,
		Name:      shard,
	}}}
}

func RoleForGroup(group string) string {
	g := strings.ToLower(strings.TrimSpace(group))
	if strings.Contains(g, "router") {
		return meta.RoleRouter
	}
	return meta.RoleStorage
}
