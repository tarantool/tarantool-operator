package controller

import (
	"context"
	"sort"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
	sdkconfig "tarantool-operator/pkg/sdk/config"
	"tarantool-operator/pkg/sdk/metrics"
	"tarantool-operator/pkg/sdk/platform"
)

const (
	ttClusterIndexName = "spec.clusterName"
	requeueMultiCR     = 15 * time.Second

	ttPhasePending     = "Pending"
	ttPhaseRunning     = "Running"
	ttPhaseFailed      = "Failed"
	ttPhaseProgressing = "Progressing"
	ttPhasePaused      = "ReconcilePaused"
)

// TtClusterReconciler runs the platform pipeline and mirrors aggregate status.
type TtClusterReconciler struct {
	client.Client
	Scheme                      *runtime.Scheme
	MaxConcurrentReconciles     int
	Pipeline                    ClusterPipelineRunner
	DefaultJobsImage            string
	DefaultInstanceManagerImage string
	ManagedProduct              string
}

// +kubebuilder:rbac:groups=tarantool.example.org,resources=ttclusters,verbs=get;list;watch;update;patch
// +kubebuilder:rbac:groups=tarantool.example.org,resources=ttclusters/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=tarantool.example.org,resources=ttreplicasets,verbs=get;list;watch
// +kubebuilder:rbac:groups=monitoring.coreos.com,resources=servicemonitors;prometheusrules,verbs=get;list;watch;create;update;patch;delete

func (r *TtClusterReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var cluster ttv2alpha1.TtCluster
	if gerr := r.Get(ctx, req.NamespacedName, &cluster); gerr != nil {
		if apierrors.IsNotFound(gerr) {
			metrics.SetClusterPhase(req.Namespace, req.Name, "", "")
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, gerr
	}
	if !clusterManagedBy(&cluster, r.ManagedProduct) {
		return ctrl.Result{}, nil
	}
	start := time.Now()
	res, err := r.reconcileManaged(ctx, req, &cluster)
	metrics.ObserveReconcile(metricsMode(&cluster), metrics.ResultOf(res, err), time.Since(start))
	return res, err
}

// reconcileManaged runs a reconcile for a cluster this controller owns.
func (r *TtClusterReconciler) reconcileManaged(ctx context.Context, req ctrl.Request, cluster *ttv2alpha1.TtCluster) (ctrl.Result, error) {
	if platform.ReconciliationPaused(cluster.Annotations) {
		return ctrl.Result{}, r.patchTtClusterStatus(ctx, req, func(st *ttv2alpha1.TtClusterStatus) {
			st.Phase = ttPhasePaused
			st.Ready = false
			st.Failure = nil
		})
	}
	pipe := r.Pipeline
	if pipe.Client == nil {
		pipe = ClusterPipelineRunner{
			Client:                      r.Client,
			Scheme:                      r.Scheme,
			Wiring:                      r.Pipeline.Wiring,
			DefaultJobsImage:            r.DefaultJobsImage,
			DefaultInstanceManagerImage: r.DefaultInstanceManagerImage,
		}
	}
	return pipe.Reconcile(ctx, req, cluster)
}

func (r *TtClusterReconciler) aggregateReplicasetStatus(ctx context.Context, req ctrl.Request, cluster *ttv2alpha1.TtCluster) error {
	var rsList ttv2alpha1.TtReplicasetList
	if err := r.List(ctx, &rsList, client.InNamespace(cluster.Namespace), client.MatchingFields{
		ttClusterIndexName: cluster.Name,
	}); err != nil {
		return err
	}
	replicaStatus := make([]commonv1.GroupReplicaStatus, 0, len(rsList.Items))
	groupReady := map[string]int32{}
	groupTotal := map[string]int32{}
	var totalReady, totalDesired int32
	for i := range rsList.Items {
		rs := &rsList.Items[i]
		replicaStatus = append(replicaStatus, commonv1.GroupReplicaStatus{
			Name:          rs.Name,
			Group:         rs.Spec.Group,
			Replicas:      rs.Spec.Replicas,
			ReadyReplicas: rs.Status.ReadyReplicas,
		})
		groupReady[rs.Spec.Group] += rs.Status.ReadyReplicas
		groupTotal[rs.Spec.Group] += rs.Spec.Replicas
		totalReady += rs.Status.ReadyReplicas
		totalDesired += rs.Spec.Replicas
	}
	groups := make([]commonv1.GroupStatus, 0, len(groupTotal))
	for g, desired := range groupTotal {
		groups = append(groups, commonv1.GroupStatus{
			Name:          g,
			Replicas:      desired,
			ReadyReplicas: groupReady[g],
		})
	}
	// Lists in status must come out in a fixed order: a different order is a
	// status change, and every status change triggers the next reconcile.
	sort.Slice(replicaStatus, func(i, j int) bool { return replicaStatus[i].Name < replicaStatus[j].Name })
	sort.Slice(groups, func(i, j int) bool { return groups[i].Name < groups[j].Name })
	return r.patchTtClusterStatus(ctx, req, func(st *ttv2alpha1.TtClusterStatus) {
		st.Replicasets = replicaStatus
		st.Groups = groups
		// Pods that are all ready do not make the cluster Ready: the pipeline
		// may still bootstrap vshard. Only the pipeline sink reports Ready, so
		// two writers never fight over the condition. A missing pod does end it.
		if totalDesired > 0 && totalReady < totalDesired {
			st.Ready = false
			setTtCondition(st, "Ready", metav1.ConditionFalse, "PodsNotReady", "waiting for replicas", cluster.Generation)
		}
	})
}

func (r *TtClusterReconciler) syncPublishFingerprint(ctx context.Context, req ctrl.Request, cluster *ttv2alpha1.TtCluster) error {
	if cluster.Annotations == nil {
		return nil
	}
	fp := cluster.Annotations[sdkconfig.AnnotationConfigPublished]
	if fp == "" || fp == cluster.Status.ConfigPublishFingerprint {
		return nil
	}
	return r.patchTtClusterStatus(ctx, req, func(st *ttv2alpha1.TtClusterStatus) {
		st.ConfigPublishFingerprint = fp
	})
}

func (r *TtClusterReconciler) patchTtClusterStatus(ctx context.Context, req ctrl.Request, mutate func(*ttv2alpha1.TtClusterStatus)) error {
	return retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		var cur ttv2alpha1.TtCluster
		if err := r.Get(ctx, req.NamespacedName, &cur); err != nil {
			return err
		}
		base := cur.DeepCopy()
		mutate(&cur.Status)
		if err := r.Status().Patch(ctx, &cur, client.MergeFrom(base)); err != nil {
			return err
		}
		metrics.SetClusterPhase(cur.Namespace, cur.Name, cur.Status.Phase, metricsMode(&cur))
		return nil
	})
}

// metricsMode labels cluster metrics with the owning product, "tt" when none.
func metricsMode(cluster *ttv2alpha1.TtCluster) string {
	if id := productID(cluster); id != "" {
		return id
	}
	return "tt"
}

func (r *TtClusterReconciler) SetupWithManager(_ context.Context, mgr ctrl.Manager) error {
	if r.Scheme == nil {
		r.Scheme = mgr.GetScheme()
	}
	maxConc := r.MaxConcurrentReconciles
	if maxConc < 1 {
		maxConc = 10
	}
	builder := ctrl.NewControllerManagedBy(mgr).
		WithOptions(controller.Options{MaxConcurrentReconciles: maxConc}).
		For(&ttv2alpha1.TtCluster{}).
		Watches(&ttv2alpha1.TtReplicaset{}, handler.EnqueueRequestsFromMapFunc(r.mapReplicasetToCluster))
	for _, w := range r.Pipeline.Wiring.ExtraWatches {
		builder = builder.Watches(w.Object, handler.EnqueueRequestsFromMapFunc(w.MapFunc))
	}
	return builder.Complete(r)
}

func (r *TtClusterReconciler) mapReplicasetToCluster(_ context.Context, obj client.Object) []reconcile.Request {
	rs, ok := obj.(*ttv2alpha1.TtReplicaset)
	if !ok || strings.TrimSpace(rs.Spec.ClusterName) == "" {
		return nil
	}
	return []reconcile.Request{{NamespacedName: types.NamespacedName{
		Namespace: rs.Namespace,
		Name:      rs.Spec.ClusterName,
	}}}
}

func setTtCondition(st *ttv2alpha1.TtClusterStatus, typ string, status metav1.ConditionStatus, reason, msg string, observedGen int64) {
	if st == nil {
		return
	}
	now := metav1.Now()
	for i := range st.Conditions {
		if st.Conditions[i].Type != typ {
			continue
		}
		if st.Conditions[i].Status != status {
			st.Conditions[i].LastTransitionTime = now
		}
		st.Conditions[i].Status = status
		st.Conditions[i].Reason = reason
		st.Conditions[i].Message = msg
		if observedGen > 0 {
			st.Conditions[i].ObservedGeneration = observedGen
		}
		return
	}
	st.Conditions = append(st.Conditions, metav1.Condition{
		Type:               typ,
		Status:             status,
		Reason:             reason,
		Message:            msg,
		LastTransitionTime: now,
		ObservedGeneration: observedGen,
	})
}

func aggregateReplicaRows(existing []commonv1.GroupReplicaStatus, ready, desired int32) []commonv1.GroupReplicaStatus {
	if len(existing) == 0 {
		return existing
	}
	_ = ready
	_ = desired
	return existing
}
