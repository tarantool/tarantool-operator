package config

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"tarantool-operator/pkg/sdk/cluster"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload/meta"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func restartHandle() *cluster.Handle {
	obj := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: "ns", UID: "uid-1"}}
	return &cluster.Handle{
		Object: obj,
		Labels: meta.DefaultLabelScheme(),
		Config: sdktypes.ConfigDesire{
			Hierarchy: sdktypes.ConfigHierarchy{
				Global: map[string]any{
					"memtx": map[string]any{"memory": int64(512 << 20)},
					"wal":   map[string]any{"mode": "write"},
				},
			},
		},
		Plat: sdktypes.PlatformSpec{PrimaryUpdateMethod: "restart"},
	}
}

func storagePod(name, ann string, replica int, primary bool) *corev1.Pod {
	labels := map[string]string{
		meta.AppNameKey:   meta.AppNameVal,
		meta.InstanceKey:  "demo",
		meta.LabelRole:    meta.RoleStorage,
		meta.LabelShard:   "0",
		meta.LabelReplica: fmt.Sprintf("%d", replica),
	}
	if primary {
		labels[meta.LabelVShardRole] = meta.VShardRolePrimary
	} else {
		labels[meta.LabelVShardRole] = meta.VShardRoleReplica
	}
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: name, Namespace: "ns", Labels: labels,
			Annotations: map[string]string{AnnotationConfigRestart: ann},
			OwnerReferences: []metav1.OwnerReference{{
				APIVersion: "v1", Kind: "ConfigMap", Name: "demo", UID: "uid-1", Controller: boolPtr(true),
			}},
		},
		Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "img"}}},
	}
}

func restartScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(s)
	return s
}

func TestReconcileConfigRestart_NoPods(t *testing.T) {
	t.Parallel()
	h := restartHandle()
	scheme := restartScheme(t)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).Build()
	if _, err := (&Reconciler{Client: c, Scheme: scheme}).ReconcileConfigRestart(context.Background(), h); err != nil {
		t.Fatal(err)
	}
}

func TestReconcileConfigRestart_PatchMemtxIncrease(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	h := restartHandle()
	wantAnn := "memtx=536870912;wal=write"
	pod := storagePod("demo-storage-0-0", "memtx=268435456;wal=write", 0, true)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, pod).Build()
	r := &Reconciler{Client: c}
	res, err := r.ReconcileConfigRestart(context.Background(), h)
	if err != nil {
		t.Fatal(err)
	}
	if res.Patched != 1 || !res.Done || res.Deleted != "" {
		t.Fatalf("%+v", res)
	}
	got := &corev1.Pod{}
	if err := c.Get(context.Background(), client.ObjectKeyFromObject(pod), got); err != nil {
		t.Fatal(err)
	}
	if got.Annotations[AnnotationConfigRestart] != wantAnn {
		t.Fatalf("ann=%q", got.Annotations[AnnotationConfigRestart])
	}
}

func TestReconcileConfigRestart_DoneAllMatch(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	h := restartHandle()
	ann := "memtx=536870912;wal=write"
	pod := storagePod("demo-storage-0-0", ann, 0, true)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, pod).Build()
	r := &Reconciler{Client: c}
	res, err := r.ReconcileConfigRestart(context.Background(), h)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Done || res.Pending != 0 || res.Deleted != "" || res.InProgress {
		t.Fatalf("%+v", res)
	}
}

func TestReconcileConfigRestart_SwitchoverWaitsForPeer(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	h := restartHandle()
	h.Plat.PrimaryUpdateMethod = "switchover"
	primary := storagePod("demo-storage-0-0", "memtx=536870912;wal=fsync", 0, true)
	replica := storagePod("demo-storage-0-1", "memtx=536870912;wal=write", 1, false)
	c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&corev1.Pod{}).WithObjects(h.Object, primary, replica).Build()
	r := &Reconciler{Client: c}
	res, err := r.ReconcileConfigRestart(context.Background(), h)
	if err != nil {
		t.Fatal(err)
	}
	if !res.InProgress || res.Deleted != "" || !strings.Contains(res.Message, "waiting for ready peer") {
		t.Fatalf("%+v", res)
	}
	replica.Status.Conditions = []corev1.PodCondition{
		{Type: corev1.PodReady, Status: corev1.ConditionTrue},
	}
	if err := c.Status().Update(context.Background(), replica); err != nil {
		t.Fatal(err)
	}
	res, err = r.ReconcileConfigRestart(context.Background(), h)
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted != "demo-storage-0-0" || !res.InProgress {
		t.Fatalf("%+v", res)
	}
}

func TestReconcileConfigRestart_WalChangeDeletes(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	h := restartHandle()
	pod := storagePod("demo-storage-0-1", "memtx=536870912;wal=fsync", 1, false)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, pod).Build()
	r := &Reconciler{Client: c}
	res, err := r.ReconcileConfigRestart(context.Background(), h)
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted != "demo-storage-0-1" || !res.InProgress {
		t.Fatalf("%+v", res)
	}
}

func TestApplyConfigRestartAnnotation(t *testing.T) {
	t.Parallel()
	ApplyConfigRestartAnnotation(nil, nil)
	pod := &corev1.Pod{}
	ApplyConfigRestartAnnotation(pod, restartHandle())
	if pod.Annotations[AnnotationConfigRestart] == "" {
		t.Fatal("missing annotation")
	}
}

func TestReconcileConfigRestart_DefaultLabelsAndForeignPods(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	h := restartHandle()
	h.Labels = sdktypes.LabelScheme{}
	owned := storagePod("demo-storage-0-1", "memtx=536870912;wal=fsync", 1, false)
	foreign := storagePod("foreign-storage-0-0", "memtx=536870912;wal=fsync", 0, false)
	foreign.OwnerReferences = nil
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, owned, foreign).Build()
	res, err := (&Reconciler{Client: c}).ReconcileConfigRestart(context.Background(), h)
	if err != nil || res.Deleted != "demo-storage-0-1" {
		t.Fatalf("%+v err=%v", res, err)
	}
}

func TestReconcileConfigRestart_InvalidAnnotationDeletes(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	h := restartHandle()
	pod := storagePod("demo-storage-0-1", "not-valid", 1, false)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, pod).Build()
	res, err := (&Reconciler{Client: c}).ReconcileConfigRestart(context.Background(), h)
	if err != nil || res.Deleted != "demo-storage-0-1" {
		t.Fatalf("%+v err=%v", res, err)
	}
}

func TestReconcileConfigRestart_SortsReplicasBeforePrimary(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	h := restartHandle()
	primary := storagePod("demo-storage-0-0", "memtx=536870912;wal=fsync", 0, true)
	replica := storagePod("demo-storage-0-1", "memtx=536870912;wal=fsync", 1, false)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, primary, replica).Build()
	res, err := (&Reconciler{Client: c}).ReconcileConfigRestart(context.Background(), h)
	if err != nil || res.Deleted != "demo-storage-0-1" {
		t.Fatalf("%+v err=%v", res, err)
	}
}

func TestReconcileConfigRestart_ListError(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	h := restartHandle()
	boom := fmt.Errorf("list boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object).
		WithInterceptorFuncs(interceptor.Funcs{
			List: func(ctx context.Context, cl client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				if _, ok := list.(*corev1.PodList); ok {
					return boom
				}
				return cl.List(ctx, list, opts...)
			},
		}).Build()
	_, err := (&Reconciler{Client: c}).ReconcileConfigRestart(context.Background(), h)
	if !errors.Is(err, boom) {
		t.Fatalf("err=%v", err)
	}
}

func TestReconcileConfigRestart_PatchError(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	h := restartHandle()
	pod := storagePod("demo-storage-0-0", "memtx=268435456;wal=write", 0, true)
	boom := fmt.Errorf("patch boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, pod).
		WithInterceptorFuncs(interceptor.Funcs{
			Patch: func(ctx context.Context, cl client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
				if _, ok := obj.(*corev1.Pod); ok {
					return boom
				}
				return cl.Patch(ctx, obj, patch, opts...)
			},
		}).Build()
	_, err := (&Reconciler{Client: c}).ReconcileConfigRestart(context.Background(), h)
	if err == nil || !strings.Contains(err.Error(), "patch config-restart") {
		t.Fatalf("err=%v", err)
	}
}

func TestReconcileConfigRestart_DeleteError(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	h := restartHandle()
	pod := storagePod("demo-storage-0-1", "memtx=536870912;wal=fsync", 1, false)
	boom := fmt.Errorf("delete boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(h.Object, pod).
		WithInterceptorFuncs(interceptor.Funcs{
			Delete: func(ctx context.Context, cl client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
				if _, ok := obj.(*corev1.Pod); ok {
					return boom
				}
				return cl.Delete(ctx, obj, opts...)
			},
		}).Build()
	_, err := (&Reconciler{Client: c}).ReconcileConfigRestart(context.Background(), h)
	if err == nil || !strings.Contains(err.Error(), "delete pod") {
		t.Fatalf("err=%v", err)
	}
}

func TestParseConfigRestart_Edges(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in  string
		ok  bool
		err string
	}{
		{"", false, "empty"},
		{"memtx=abc;wal=write", false, "memtx"},
		{"memtx=0;wal=write", false, "> 0"},
		{"memtx=100;wal=", false, "wal"},
		{"memtx=100", false, "incomplete"},
		{"memtx=268435456;wal=write", true, ""},
		{"memtx=268435456;wal=write;garbage", true, ""},
		{"badpart;memtx=268435456;wal=write", true, ""},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			t.Parallel()
			got, err := parseConfigRestart(tc.in)
			if tc.ok {
				if err != nil || got.Memtx != 268435456 || got.Wal != "write" {
					t.Fatalf("got=%+v err=%v", got, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Fatalf("err=%v want %q", err, tc.err)
			}
		})
	}
}

func TestConfigRestartNeedsRestartAndPatch(t *testing.T) {
	t.Parallel()
	want := configRestartWant{Memtx: 256 << 20, Wal: "write"}
	got := configRestartWant{Memtx: 512 << 20, Wal: "write"}
	if !configRestartNeedsRestart(got, true, want) {
		t.Fatal("memtx decrease needs restart")
	}
	if configRestartNeedsPatch(got, true, want) {
		t.Fatal("memtx decrease does not patch")
	}
	got = configRestartWant{Memtx: 512 << 20, Wal: "fsync"}
	want = configRestartWant{Memtx: 512 << 20, Wal: "write"}
	if !configRestartNeedsRestart(got, true, want) {
		t.Fatal("wal change needs restart")
	}
	if configRestartNeedsPatch(got, true, want) {
		t.Fatal("wal change does not patch")
	}
	got = configRestartWant{Memtx: 256 << 20, Wal: "write"}
	want = configRestartWant{Memtx: 512 << 20, Wal: "write"}
	if configRestartNeedsRestart(got, true, want) {
		t.Fatal("memtx increase same wal no restart")
	}
	if !configRestartNeedsPatch(got, true, want) {
		t.Fatal("memtx increase patches")
	}
	if configRestartNeedsPatch(got, false, want) {
		t.Fatal("invalid ann does not patch")
	}
}

func TestConfigRestartHasReadyPeer(t *testing.T) {
	t.Parallel()
	primary := corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo-storage-0-0",
			Labels: map[string]string{
				meta.LabelRole: meta.RoleStorage, meta.LabelShard: "0",
			},
		},
	}
	replicaNotReady := configRestartMember{Pod: corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo-storage-0-1",
			Labels: map[string]string{
				meta.LabelRole: meta.RoleStorage, meta.LabelShard: "0",
			},
		},
	}}
	members := []configRestartMember{{Pod: primary}, replicaNotReady}
	if configRestartHasReadyPeer(members, primary) {
		t.Fatal("no ready peer")
	}
	replicaReady := configRestartMember{Pod: corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo-storage-0-1",
			Labels: map[string]string{
				meta.LabelRole: meta.RoleStorage, meta.LabelShard: "0",
			},
		},
		Status: corev1.PodStatus{Conditions: []corev1.PodCondition{
			{Type: corev1.PodReady, Status: corev1.ConditionTrue},
		}},
	}}
	if !configRestartHasReadyPeer([]configRestartMember{{Pod: primary}, replicaReady}, primary) {
		t.Fatal("ready peer")
	}
	replicaOtherShard := configRestartMember{Pod: corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo-storage-1-1",
			Labels: map[string]string{
				meta.LabelRole: meta.RoleStorage, meta.LabelShard: "1",
			},
		},
		Status: corev1.PodStatus{Conditions: []corev1.PodCondition{
			{Type: corev1.PodReady, Status: corev1.ConditionTrue},
		}},
	}}
	if configRestartHasReadyPeer([]configRestartMember{{Pod: primary}, replicaOtherShard}, primary) {
		t.Fatal("other shard peer ignored")
	}
}

func TestIsConfigRestartPrimary_ReplicaLabel(t *testing.T) {
	t.Parallel()
	p := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{meta.LabelVShardRole: "replica"}}}
	if isConfigRestartPrimary(p, 0) {
		t.Fatal("explicit replica")
	}
	p2 := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{}}}
	if !isConfigRestartPrimary(p2, 0) || isConfigRestartPrimary(p2, 1) {
		t.Fatal("replica index fallback")
	}
}
