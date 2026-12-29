package controller

import (
	"context"
	"errors"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	sdkcluster "tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/metrics"
)

// The registry is process-wide, so every test uses its own product label.
func metricTt(name, product string, paused bool) *ttv2alpha1.TtCluster {
	tt := pausedTt(name, paused)
	if tt.Annotations == nil {
		tt.Annotations = map[string]string{}
	}
	tt.Annotations[annProductTarantool] = product
	return tt
}

func metricReq(name string) ctrl.Request {
	return ctrl.Request{NamespacedName: types.NamespacedName{Namespace: pauseNS, Name: name}}
}

func metricReconciler(c client.Client, build func(context.Context, client.Client, *ttv2alpha1.TtCluster) (*sdkcluster.Handle, bool, error)) *TtClusterReconciler {
	return &TtClusterReconciler{
		Client: c, Scheme: c.Scheme(),
		Pipeline: ClusterPipelineRunner{Client: c, Scheme: c.Scheme(), Wiring: ClusterWiring{BuildCluster: build}},
	}
}

func pendingBuild(context.Context, client.Client, *ttv2alpha1.TtCluster) (*sdkcluster.Handle, bool, error) {
	return nil, true, nil
}

func TestTtCluster_CountsReconcileResults(t *testing.T) {
	t.Parallel()
	c := pauseTtClient(t, metricTt("a", "mt-results", false))
	r := metricReconciler(c, pendingBuild)
	if _, err := r.Reconcile(context.Background(), metricReq("a")); err != nil {
		t.Fatal(err)
	}
	if got := testutil.ToFloat64(metrics.ReconcileTotal.WithLabelValues("mt-results", metrics.ResultRequeue)); got != 1 {
		t.Fatalf("requeue count = %v, want 1", got)
	}

	boom := errors.New("boom")
	r = metricReconciler(c, func(context.Context, client.Client, *ttv2alpha1.TtCluster) (*sdkcluster.Handle, bool, error) {
		return nil, false, boom
	})
	if _, err := r.Reconcile(context.Background(), metricReq("a")); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if got := testutil.ToFloat64(metrics.ReconcileTotal.WithLabelValues("mt-results", metrics.ResultError)); got != 1 {
		t.Fatalf("error count = %v, want 1", got)
	}
	if n := testutil.CollectAndCount(metrics.ReconcileDuration); n == 0 {
		t.Fatal("no duration observed")
	}
}

func TestTtCluster_PhaseGaugeFollowsStatusAndDeletion(t *testing.T) {
	t.Parallel()
	c := pauseTtClient(t, metricTt("p", "mt-phase", true))
	r := metricReconciler(c, pendingBuild)
	if _, err := r.Reconcile(context.Background(), metricReq("p")); err != nil {
		t.Fatal(err)
	}
	gauge := func() float64 {
		return testutil.ToFloat64(metrics.ClusterPhase.WithLabelValues(ttPhasePaused, "mt-phase"))
	}
	if got := gauge(); got != 1 {
		t.Fatalf("paused gauge = %v, want 1", got)
	}
	if err := c.Delete(context.Background(), metricTt("p", "mt-phase", true)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Reconcile(context.Background(), metricReq("p")); err != nil {
		t.Fatal(err)
	}
	if got := gauge(); got != 0 {
		t.Fatalf("gauge after delete = %v, want 0", got)
	}
}

func TestPipelineSink_CountsOperations(t *testing.T) {
	t.Parallel()
	tt := metricTt("s", "mt-ops", false)
	c := pauseTtClient(t, tt)
	runner := &ClusterPipelineRunner{Client: c, Scheme: c.Scheme()}
	sink := &pipelineStatusSink{runner: runner, ctx: context.Background(), req: metricReq("s"), cluster: tt}
	count := func(step, result string) float64 {
		return testutil.ToFloat64(metrics.OperationTotal.WithLabelValues(step, result))
	}
	beforeProg, beforeFail, beforeReady := count("MtStep", "progressing"), count("MtFail", "failed"), count("Ready", "ok")
	if err := sink.SetProgressing("MtStep", "m", 0, 1); err != nil {
		t.Fatal(err)
	}
	if err := sink.SetFailed("MtFail", "m"); err != nil {
		t.Fatal(err)
	}
	if err := sink.SetReady("m", 1, 1); err != nil {
		t.Fatal(err)
	}
	if got := count("MtStep", "progressing") - beforeProg; got != 1 {
		t.Fatalf("progressing delta = %v", got)
	}
	if got := count("MtFail", "failed") - beforeFail; got != 1 {
		t.Fatalf("failed delta = %v", got)
	}
	// Other parallel tests may also report Ready, so only a lower bound holds.
	if got := count("Ready", "ok") - beforeReady; got < 1 {
		t.Fatalf("ready delta = %v", got)
	}
}
