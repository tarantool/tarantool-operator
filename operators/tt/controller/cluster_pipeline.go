package controller

import (
	"context"
	"fmt"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	sdkcluster "tarantool-operator/pkg/sdk/cluster"
	sdkconfig "tarantool-operator/pkg/sdk/config"
	"tarantool-operator/pkg/sdk/failure"
	"tarantool-operator/pkg/sdk/metrics"
	"tarantool-operator/pkg/sdk/pipeline"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload"
)

// ClusterPipelineRunner executes the platform pipeline for one TtCluster graph.
type ClusterPipelineRunner struct {
	Client                      client.Client
	Scheme                      *runtime.Scheme
	Wiring                      ClusterWiring
	DefaultJobsImage            string
	DefaultInstanceManagerImage string
}

// Reconcile runs config/workload pipeline and updates TtCluster status.
func (r *ClusterPipelineRunner) Reconcile(ctx context.Context, req ctrl.Request, cluster *ttv2alpha1.TtCluster) (ctrl.Result, error) {
	if cluster == nil {
		return ctrl.Result{}, nil
	}
	log.FromContext(ctx).V(1).Info("reconcile cluster", "name", cluster.Name)
	h, pending, err := r.buildHandle(ctx, cluster)
	if err != nil {
		return ctrl.Result{}, err
	}
	if pending {
		_ = r.patchTtClusterStatus(ctx, req, func(st *ttv2alpha1.TtClusterStatus) {
			st.Phase = ttPhasePending
			st.Ready = false
			st.Failure = nil
		})
		return ctrl.Result{RequeueAfter: requeueMultiCR}, nil
	}
	if h == nil {
		return ctrl.Result{}, nil
	}
	if err := r.patchConfigOverrideCondition(ctx, req, h); err != nil {
		return ctrl.Result{}, err
	}

	jobsImage := workload.ResolveJobsImage(h, r.DefaultJobsImage)
	wr := &workload.Reconciler{
		Client:                      r.Client,
		Scheme:                      r.Scheme,
		DefaultInstanceManagerImage: r.DefaultInstanceManagerImage,
	}
	clusterEnsurer := &workload.ClusterEnsurer{Reconciler: wr}
	sink := &pipelineStatusSink{runner: r, ctx: ctx, req: req, cluster: cluster}
	pipeOpts := sdktypes.PipelineOptions{
		Client:    r.Client,
		Scheme:    r.Scheme,
		Hooks:     h.Hooks,
		Labels:    h.Labels,
		Mutator:   h.Mutator,
		Augmenter: h.Augmenter,
		Sink:      sink,
		Workloads: clusterEnsurer,
		JobsImage: jobsImage,
	}
	if r.Wiring.BuildAddons != nil {
		addons, aerr := r.Wiring.BuildAddons(ctx, r.Client, r.Scheme, cluster, h, jobsImage)
		if aerr != nil {
			return ctrl.Result{}, aerr
		}
		if addons != nil {
			pipeOpts.Addons = addons
		}
	}
	pipe := &pipeline.Reconciler{Options: pipeOpts}
	res, err := pipe.Reconcile(ctx, h)
	if err != nil {
		return res, err
	}
	if err := r.aggregateReplicasetStatus(ctx, req, cluster); err != nil {
		return ctrl.Result{}, err
	}
	if err := r.syncPublishFingerprint(ctx, req, cluster); err != nil {
		return ctrl.Result{}, err
	}
	return res, nil
}

func (r *ClusterPipelineRunner) patchConfigOverrideCondition(ctx context.Context, req ctrl.Request, h *sdkcluster.Handle) error {
	if h == nil {
		return nil
	}
	paths := sdkconfig.DetectComputedOverrides(h.Config.Hierarchy)
	return r.patchTtClusterStatus(ctx, req, func(st *ttv2alpha1.TtClusterStatus) {
		if len(paths) == 0 {
			setTtCondition(st, sdkconfig.ConditionConfigOverridden, metav1.ConditionFalse, "None", "no operator-owned key conflicts", h.Object.GetGeneration())
			return
		}
		setTtCondition(st, sdkconfig.ConditionConfigOverridden, metav1.ConditionTrue, "ComputedKeysIgnored", sdkconfig.OverridesMessage(paths), h.Object.GetGeneration())
	})
}

func (r *ClusterPipelineRunner) buildHandle(ctx context.Context, cluster *ttv2alpha1.TtCluster) (*sdkcluster.Handle, bool, error) {
	if r.Wiring.BuildCluster == nil {
		return nil, false, fmt.Errorf("ClusterPipelineRunner.Wiring.BuildCluster is required")
	}
	return r.Wiring.BuildCluster(ctx, r.Client, cluster)
}

type pipelineStatusSink struct {
	runner  *ClusterPipelineRunner
	ctx     context.Context
	req     ctrl.Request
	cluster *ttv2alpha1.TtCluster
}

var _ sdktypes.StatusSink = (*pipelineStatusSink)(nil)

func (s *pipelineStatusSink) SetProgressing(reason, msg string, ready, desired int32) error {
	metrics.ObserveOperation(reason, "progressing")
	return s.runner.patchTtClusterStatus(s.ctx, s.req, func(st *ttv2alpha1.TtClusterStatus) {
		st.Phase = ttPhaseProgressing
		st.Ready = false
		st.Failure = nil
		st.Replicasets = aggregateReplicaRows(st.Replicasets, ready, desired)
		setTtCondition(st, "Progressing", metav1.ConditionTrue, reason, msg, s.cluster.Generation)
	})
}

func (s *pipelineStatusSink) SetFailed(reason, msg string, refs ...sdktypes.ObjectRef) error {
	metrics.ObserveOperation(reason, "failed")
	return s.runner.patchTtClusterStatus(s.ctx, s.req, func(st *ttv2alpha1.TtClusterStatus) {
		st.Phase = ttPhaseFailed
		st.Ready = false
		st.Failure = failure.Build(reason, msg, refs...)
		setTtCondition(st, "Progressing", metav1.ConditionFalse, reason, msg, s.cluster.Generation)
		setTtCondition(st, "Ready", metav1.ConditionFalse, reason, msg, s.cluster.Generation)
	})
}

func (s *pipelineStatusSink) SetReady(msg string, ready, desired int32) error {
	metrics.ObserveOperation("Ready", "ok")
	return s.runner.patchTtClusterStatus(s.ctx, s.req, func(st *ttv2alpha1.TtClusterStatus) {
		st.Phase = ttPhaseRunning
		st.Ready = true
		st.Failure = nil
		st.Replicasets = aggregateReplicaRows(st.Replicasets, ready, desired)
		setTtCondition(st, "Progressing", metav1.ConditionFalse, "PodsReady", msg, s.cluster.Generation)
		setTtCondition(st, "Ready", metav1.ConditionTrue, "PodsReady", msg, s.cluster.Generation)
	})
}

func (s *pipelineStatusSink) Annotate(key, value string) error {
	var latest ttv2alpha1.TtCluster
	if err := s.runner.Client.Get(s.ctx, s.req.NamespacedName, &latest); err != nil {
		return err
	}
	base := latest.DeepCopy()
	if latest.Annotations == nil {
		latest.Annotations = map[string]string{}
	}
	latest.Annotations[key] = value
	return s.runner.Client.Patch(s.ctx, &latest, client.MergeFrom(base))
}

func (r *ClusterPipelineRunner) aggregateReplicasetStatus(ctx context.Context, req ctrl.Request, cluster *ttv2alpha1.TtCluster) error {
	runner := &TtClusterReconciler{Client: r.Client}
	return runner.aggregateReplicasetStatus(ctx, req, cluster)
}

func (r *ClusterPipelineRunner) syncPublishFingerprint(ctx context.Context, req ctrl.Request, cluster *ttv2alpha1.TtCluster) error {
	runner := &TtClusterReconciler{Client: r.Client}
	return runner.syncPublishFingerprint(ctx, req, cluster)
}

func (r *ClusterPipelineRunner) patchTtClusterStatus(ctx context.Context, req ctrl.Request, mutate func(*ttv2alpha1.TtClusterStatus)) error {
	runner := &TtClusterReconciler{Client: r.Client}
	return runner.patchTtClusterStatus(ctx, req, mutate)
}
