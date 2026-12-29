package controller

import (
	"context"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/event"

	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
	sdkcluster "tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/platform"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload"
)

const pauseNS = "ns"

func pauseScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	if err := ttv2alpha1.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	return s
}

func pausedTt(name string, paused bool) *ttv2alpha1.TtCluster {
	tt := &ttv2alpha1.TtCluster{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: pauseNS}}
	if paused {
		tt.Annotations = map[string]string{platform.AnnReconciliationLoop: "disabled"}
	}
	return tt
}

func pauseTtClient(t *testing.T, objs ...client.Object) client.Client {
	t.Helper()
	return fake.NewClientBuilder().WithScheme(pauseScheme(t)).
		WithStatusSubresource(&ttv2alpha1.TtCluster{}, &ttv2alpha1.TtReplicaset{}).
		WithObjects(objs...).Build()
}

func TestTtCluster_PausedSkipsPipeline(t *testing.T) {
	t.Parallel()
	c := pauseTtClient(t, pausedTt("demo", true))
	built := false
	r := &TtClusterReconciler{
		Client: c, Scheme: c.Scheme(),
		Pipeline: ClusterPipelineRunner{
			Client: c, Scheme: c.Scheme(),
			Wiring: ClusterWiring{
				BuildCluster: func(context.Context, client.Client, *ttv2alpha1.TtCluster) (*sdkcluster.Handle, bool, error) {
					built = true
					return nil, true, nil
				},
			},
		},
	}
	res, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: pauseNS, Name: "demo"}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsZero() {
		t.Fatalf("result = %+v, want none", res)
	}
	if built {
		t.Fatal("the pipeline must not run while paused")
	}
	var got ttv2alpha1.TtCluster
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: pauseNS, Name: "demo"}, &got); err != nil {
		t.Fatal(err)
	}
	if got.Status.Phase != "ReconcilePaused" {
		t.Fatalf("phase = %q", got.Status.Phase)
	}
}

func TestTtCluster_NotPausedRunsPipeline(t *testing.T) {
	t.Parallel()
	c := pauseTtClient(t, pausedTt("demo", false))
	built := false
	r := &TtClusterReconciler{
		Client: c, Scheme: c.Scheme(),
		Pipeline: ClusterPipelineRunner{
			Client: c, Scheme: c.Scheme(),
			Wiring: ClusterWiring{
				BuildCluster: func(context.Context, client.Client, *ttv2alpha1.TtCluster) (*sdkcluster.Handle, bool, error) {
					built = true
					return nil, true, nil
				},
			},
		},
	}
	_, _ = r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: pauseNS, Name: "demo"}})
	if !built {
		t.Fatal("control case: the pipeline must run when not paused")
	}
}

func TestTtReplicaset_PausedSkipsWorkloads(t *testing.T) {
	t.Parallel()
	rs := &ttv2alpha1.TtReplicaset{
		ObjectMeta: metav1.ObjectMeta{Name: "s-0", Namespace: pauseNS},
		Spec:       ttv2alpha1.TtReplicasetSpec{ClusterName: "demo", Group: "storages", Replicas: 1},
	}
	c := pauseTtClient(t, pausedTt("demo", true), rs)
	built := false
	r := &TtReplicasetReconciler{
		Client: c, Scheme: c.Scheme(),
		Wiring: ReplicasetWiring{
			Build: func(context.Context, client.Client, *ttv2alpha1.TtCluster, *ttv2alpha1.TtReplicaset) (*sdkcluster.Handle, string, workload.ReplicasetPersistence, error) {
				built = true
				return nil, "", workload.ReplicasetPersistence{}, nil
			},
		},
	}
	if _, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: pauseNS, Name: "s-0"}}); err != nil {
		t.Fatal(err)
	}
	if built {
		t.Fatal("pods must not be reconciled while the cluster is paused")
	}
}

func TestTtReplicaset_ClusterResumeRequeuesItsReplicasets(t *testing.T) {
	t.Parallel()
	mk := func(name, cluster string) *ttv2alpha1.TtReplicaset {
		return &ttv2alpha1.TtReplicaset{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: pauseNS},
			Spec:       ttv2alpha1.TtReplicasetSpec{ClusterName: cluster},
		}
	}
	c := fake.NewClientBuilder().WithScheme(pauseScheme(t)).
		WithIndex(&ttv2alpha1.TtReplicaset{}, ttClusterIndexName, func(o client.Object) []string {
			rs, _ := o.(*ttv2alpha1.TtReplicaset)
			if rs == nil {
				return nil
			}
			return []string{rs.Spec.ClusterName}
		}).
		WithObjects(mk("s-0", "demo"), mk("s-1", "demo"), mk("o-0", "other")).Build()
	r := &TtReplicasetReconciler{Client: c}
	reqs := r.mapClusterToReplicasets(context.Background(), pausedTt("demo", false))
	got := map[string]bool{}
	for _, q := range reqs {
		got[q.Name] = true
	}
	if len(got) != 2 || !got["s-0"] || !got["s-1"] {
		t.Fatalf("requests = %v, want s-0 and s-1 only", reqs)
	}
}

func TestPauseChangedPredicate(t *testing.T) {
	t.Parallel()
	p := pauseChanged()
	upd := func(a, b bool) event.UpdateEvent {
		return event.UpdateEvent{ObjectOld: pausedTt("demo", a), ObjectNew: pausedTt("demo", b)}
	}
	if !p.Update(upd(true, false)) || !p.Update(upd(false, true)) {
		t.Fatal("a pause flip must pass")
	}
	if p.Update(upd(false, false)) || p.Update(upd(true, true)) {
		t.Fatal("an update without a pause flip must not pass")
	}
	if p.Create(event.CreateEvent{Object: pausedTt("demo", true)}) {
		t.Fatal("create must not pass")
	}
}

func sinkFor(t *testing.T, c client.Client, name string) *pipelineStatusSink {
	t.Helper()
	var tt ttv2alpha1.TtCluster
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: pauseNS, Name: name}, &tt); err != nil {
		t.Fatal(err)
	}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: pauseNS, Name: name}}
	runner := &ClusterPipelineRunner{Client: c, Scheme: c.Scheme()}
	return &pipelineStatusSink{runner: runner, ctx: context.Background(), req: req, cluster: &tt}
}

func statusOf(t *testing.T, c client.Client, name string) ttv2alpha1.TtClusterStatus {
	t.Helper()
	var tt ttv2alpha1.TtCluster
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: pauseNS, Name: name}, &tt); err != nil {
		t.Fatal(err)
	}
	return tt.Status
}

func TestSink_SetFailedFillsFailure(t *testing.T) {
	t.Parallel()
	c := pauseTtClient(t, pausedTt("demo", false))
	s := sinkFor(t, c, "demo")
	if err := s.SetFailed("WorkloadFailed", "create pod: boom", sdktypes.ObjectRef{Kind: "Pod", Name: "s-0-0"}); err != nil {
		t.Fatal(err)
	}
	st := statusOf(t, c, "demo")
	if st.Failure == nil {
		t.Fatal("status.failure not set")
	}
	f := st.Failure
	if f.Reason != "WorkloadFailed" || f.Message != "create pod: boom" || f.Fix == "" ||
		f.ObjectKind != "Pod" || f.ObjectName != "s-0-0" {
		t.Fatalf("failure = %+v", f)
	}
	if st.Phase != ttPhaseFailed {
		t.Fatalf("phase = %q", st.Phase)
	}
}

func TestSink_ProgressAndReadyClearFailure(t *testing.T) {
	t.Parallel()
	for name, clear := range map[string]func(*pipelineStatusSink) error{
		"progressing": func(s *pipelineStatusSink) error { return s.SetProgressing("Rebalancing", "x", 0, 0) },
		"ready":       func(s *pipelineStatusSink) error { return s.SetReady("ok", 1, 1) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := pauseTtClient(t, pausedTt("demo", false))
			s := sinkFor(t, c, "demo")
			if err := s.SetFailed("WorkloadFailed", "boom"); err != nil {
				t.Fatal(err)
			}
			if err := clear(s); err != nil {
				t.Fatal(err)
			}
			if st := statusOf(t, c, "demo"); st.Failure != nil {
				t.Fatalf("failure not cleared: %+v", st.Failure)
			}
		})
	}
}

func TestTtCluster_PausedClearsFailure(t *testing.T) {
	t.Parallel()
	tt := pausedTt("demo", true)
	tt.Status.Failure = &commonv1.FailureStatus{Reason: "WorkloadFailed", Message: "old"}
	c := pauseTtClient(t, tt)
	r := &TtClusterReconciler{Client: c, Scheme: c.Scheme()}
	if _, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: pauseNS, Name: "demo"}}); err != nil {
		t.Fatal(err)
	}
	if st := statusOf(t, c, "demo"); st.Failure != nil {
		t.Fatalf("a paused cluster must not show a stale failure: %+v", st.Failure)
	}
}

func progressingStatus(st ttv2alpha1.TtClusterStatus) metav1.ConditionStatus {
	for _, c := range st.Conditions {
		if c.Type == "Progressing" {
			return c.Status
		}
	}
	return ""
}

// A cluster that reached Ready or Failed is no longer progressing. Leaving the
// condition True made "Progressing" lie for as long as the cluster ran.
func TestSink_ReadyAndFailedEndProgressing(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(*pipelineStatusSink) error{
		"ready":  func(s *pipelineStatusSink) error { return s.SetReady("ok", 1, 1) },
		"failed": func(s *pipelineStatusSink) error { return s.SetFailed("WorkloadFailed", "boom") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := pauseTtClient(t, pausedTt("demo", false))
			s := sinkFor(t, c, "demo")
			if err := s.SetProgressing("Bootstrapping", "vshard bootstrap in progress", 0, 0); err != nil {
				t.Fatal(err)
			}
			if got := progressingStatus(statusOf(t, c, "demo")); got != metav1.ConditionTrue {
				t.Fatalf("control: progressing = %q, want True", got)
			}
			if err := end(s); err != nil {
				t.Fatal(err)
			}
			if got := progressingStatus(statusOf(t, c, "demo")); got != metav1.ConditionFalse {
				t.Fatalf("progressing = %q after %s, want False", got, name)
			}
		})
	}
}

// Ready is reported on every finished pass. A condition that restamped its
// transition time each time would patch the status every pass, and the status
// update would trigger the next pass.
func TestSetTtCondition_KeepsTransitionTimeWhileStatusHolds(t *testing.T) {
	t.Parallel()
	st := &ttv2alpha1.TtClusterStatus{}
	setTtCondition(st, "Ready", metav1.ConditionTrue, "PodsReady", "ok", 1)
	first := st.Conditions[0].LastTransitionTime
	time.Sleep(1100 * time.Millisecond)
	setTtCondition(st, "Ready", metav1.ConditionTrue, "PodsReady", "ok", 1)
	if !st.Conditions[0].LastTransitionTime.Equal(&first) {
		t.Fatalf("transition time moved from %v to %v with the status unchanged", first, st.Conditions[0].LastTransitionTime)
	}
	setTtCondition(st, "Ready", metav1.ConditionFalse, "PodsNotReady", "no", 1)
	if st.Conditions[0].LastTransitionTime.Equal(&first) {
		t.Fatal("transition time must move when the status flips")
	}
}

func replicasetOf(name, group string) *ttv2alpha1.TtReplicaset {
	return &ttv2alpha1.TtReplicaset{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: pauseNS},
		Spec:       ttv2alpha1.TtReplicasetSpec{ClusterName: "demo", Group: group, Replicas: 1},
	}
}

// The aggregated groups came out of a map, so their order changed from pass to
// pass. Each new order was a real status change: a write, then the next pass.
func TestAggregateReplicasetStatus_OrderIsStable(t *testing.T) {
	t.Parallel()
	c := fake.NewClientBuilder().WithScheme(pauseScheme(t)).
		WithStatusSubresource(&ttv2alpha1.TtCluster{}).
		WithIndex(&ttv2alpha1.TtReplicaset{}, ttClusterIndexName, func(o client.Object) []string {
			rs, _ := o.(*ttv2alpha1.TtReplicaset)
			if rs == nil {
				return nil
			}
			return []string{rs.Spec.ClusterName}
		}).
		WithObjects(pausedTt("demo", false),
			replicasetOf("storages-002", "storages"), replicasetOf("storages-001", "storages"),
			replicasetOf("routers-001", "routers"), replicasetOf("extra-001", "extra")).Build()
	r := &TtClusterReconciler{Client: c, Scheme: c.Scheme()}
	tt := pausedTt("demo", false)
	var first string
	for i := 0; i < 25; i++ {
		if err := r.aggregateReplicasetStatus(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: pauseNS, Name: "demo"}}, tt); err != nil {
			t.Fatal(err)
		}
		st := statusOf(t, c, "demo")
		var order string
		for _, g := range st.Groups {
			order += g.Name + ","
		}
		for _, rs := range st.Replicasets {
			order += rs.Name + ","
		}
		if i == 0 {
			first = order
			continue
		}
		if order != first {
			t.Fatalf("status order changed between passes: %q then %q", first, order)
		}
	}
	if first != "extra,routers,storages,extra-001,routers-001,storages-001,storages-002," {
		t.Fatalf("order = %q, want sorted by name", first)
	}
}

// Ready belongs to the pipeline sink. The pod aggregation may withdraw it when
// a pod is missing, but must not grant it: vshard can still be unbootstrapped.
func TestAggregateReplicasetStatus_OnlyWithdrawsReady(t *testing.T) {
	t.Parallel()
	mk := func(readyReplicas int32) (*TtClusterReconciler, client.Client) {
		rs := replicasetOf("storages-001", "storages")
		rs.Status.ReadyReplicas = readyReplicas
		c := fake.NewClientBuilder().WithScheme(pauseScheme(t)).
			WithStatusSubresource(&ttv2alpha1.TtCluster{}, &ttv2alpha1.TtReplicaset{}).
			WithIndex(&ttv2alpha1.TtReplicaset{}, ttClusterIndexName, func(o client.Object) []string {
				rs, _ := o.(*ttv2alpha1.TtReplicaset)
				if rs == nil {
					return nil
				}
				return []string{rs.Spec.ClusterName}
			}).
			WithObjects(pausedTt("demo", false), rs).Build()
		return &TtClusterReconciler{Client: c, Scheme: c.Scheme()}, c
	}
	req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: pauseNS, Name: "demo"}}

	r, c := mk(1)
	if err := r.aggregateReplicasetStatus(context.Background(), req, pausedTt("demo", false)); err != nil {
		t.Fatal(err)
	}
	if st := statusOf(t, c, "demo"); st.Ready {
		t.Fatal("ready pods alone must not mark the cluster Ready")
	}

	r, c = mk(0)
	var cur ttv2alpha1.TtCluster
	if err := c.Get(context.Background(), req.NamespacedName, &cur); err != nil {
		t.Fatal(err)
	}
	cur.Status.Ready = true
	if err := c.Status().Update(context.Background(), &cur); err != nil {
		t.Fatal(err)
	}
	if err := r.aggregateReplicasetStatus(context.Background(), req, &cur); err != nil {
		t.Fatal(err)
	}
	if st := statusOf(t, c, "demo"); st.Ready {
		t.Fatal("a missing pod must withdraw Ready")
	}
}

func restoringTt(name string) *ttv2alpha1.TtCluster {
	tt := pausedTt(name, false)
	tt.Annotations = map[string]string{platform.AnnRestoreInProgress: "fp"}
	return tt
}

// A restore deletes the storage pods and its Jobs mount their volumes. While
// the cluster is held, the storage replicasets must create no pod. Routers hold
// no data and keep running.
func TestTtReplicaset_RestoreHoldsStorageButNotRouters(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		group     string
		wantBuilt bool
	}{
		{group: "storages", wantBuilt: false},
		{group: "routers", wantBuilt: true},
	} {
		t.Run(tc.group, func(t *testing.T) {
			t.Parallel()
			rs := &ttv2alpha1.TtReplicaset{
				ObjectMeta: metav1.ObjectMeta{Name: tc.group + "-001", Namespace: pauseNS},
				Spec:       ttv2alpha1.TtReplicasetSpec{ClusterName: "demo", Group: tc.group, Replicas: 1},
			}
			c := pauseTtClient(t, restoringTt("demo"), rs)
			built := false
			r := &TtReplicasetReconciler{
				Client: c, Scheme: c.Scheme(),
				Wiring: ReplicasetWiring{
					Build: func(context.Context, client.Client, *ttv2alpha1.TtCluster, *ttv2alpha1.TtReplicaset) (*sdkcluster.Handle, string, workload.ReplicasetPersistence, error) {
						built = true
						return nil, "", workload.ReplicasetPersistence{}, nil
					},
				},
			}
			if _, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: pauseNS, Name: rs.Name}}); err != nil {
				t.Fatal(err)
			}
			if built != tc.wantBuilt {
				t.Fatalf("workloads reconciled = %v, want %v", built, tc.wantBuilt)
			}
		})
	}
}

func TestClusterGateChangedPredicate(t *testing.T) {
	t.Parallel()
	p := pauseChanged()
	upd := func(old, nw *ttv2alpha1.TtCluster) event.UpdateEvent {
		return event.UpdateEvent{ObjectOld: old, ObjectNew: nw}
	}
	if !p.Update(upd(pausedTt("demo", false), restoringTt("demo"))) || !p.Update(upd(restoringTt("demo"), pausedTt("demo", false))) {
		t.Fatal("the restore hold appearing or going away must requeue the replicasets")
	}
	if p.Update(upd(restoringTt("demo"), restoringTt("demo"))) {
		t.Fatal("an update that keeps the hold must not pass")
	}
}
