package workload

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"tarantool-operator/pkg/sdk/cluster"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload/meta"
)

const (
	rsName      = "rs-a"
	rsNamespace = "ns"
)

var errRSBoom = errors.New("boom")

// rsCall is one client call seen by the fixture interceptor.
type rsCall struct {
	verb string
	kind string
	name string
}

// rsFixture drives Reconciler.ReconcileReplicaset against a fake client.
// The owner stands for the TtReplicaset CR and differs from the cluster object.
type rsFixture struct {
	t     *testing.T
	h     *cluster.Handle
	owner *corev1.ConfigMap
	rw    ReplicasetWorkload
	c     client.Client
	r     *Reconciler

	mu    sync.Mutex
	calls []rsCall
	// inject may return an error for a verb and kind pair. Set it before reconcile.
	inject func(verb, kind string) error
}

func rsOwner() *corev1.ConfigMap {
	return &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      rsName,
			Namespace: rsNamespace,
			UID:       types.UID("uid-rs"),
		},
	}
}

func newRSFixture(t *testing.T, h *cluster.Handle, role string, replicas int32, objs ...client.Object) *rsFixture {
	t.Helper()
	f := &rsFixture{t: t, h: h, owner: rsOwner()}
	scheme := testScheme(t)
	funcs := interceptor.Funcs{
		Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
			if err := f.record("get", obj, key.Name); err != nil {
				return err
			}
			return c.Get(ctx, key, obj, opts...)
		},
		List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			if err := f.record("list", list, ""); err != nil {
				return err
			}
			return c.List(ctx, list, opts...)
		},
		Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
			if err := f.record("create", obj, obj.GetName()); err != nil {
				return err
			}
			return c.Create(ctx, obj, opts...)
		},
		Update: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.UpdateOption) error {
			if err := f.record("update", obj, obj.GetName()); err != nil {
				return err
			}
			return c.Update(ctx, obj, opts...)
		},
		Patch: func(ctx context.Context, c client.WithWatch, obj client.Object, p client.Patch, opts ...client.PatchOption) error {
			if err := f.record("patch", obj, obj.GetName()); err != nil {
				return err
			}
			return c.Patch(ctx, obj, p, opts...)
		},
		Delete: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
			if err := f.record("delete", obj, obj.GetName()); err != nil {
				return err
			}
			return c.Delete(ctx, obj, opts...)
		},
	}
	all := append([]client.Object{h.Object}, objs...)
	f.c = fake.NewClientBuilder().WithScheme(scheme).WithObjects(all...).WithInterceptorFuncs(funcs).Build()
	f.r = &Reconciler{Client: f.c, Scheme: scheme}
	f.rw = ReplicasetWorkload{
		Cluster:  h,
		Owner:    f.owner,
		Name:     rsName,
		Replicas: replicas,
		Role:     role,
	}
	return f
}

func (f *rsFixture) record(verb string, obj any, name string) error {
	kind := reflect.TypeOf(obj).Elem().Name()
	f.mu.Lock()
	f.calls = append(f.calls, rsCall{verb: verb, kind: kind, name: name})
	inject := f.inject
	f.mu.Unlock()
	if inject != nil {
		return inject(verb, kind)
	}
	return nil
}

func (f *rsFixture) resetCalls() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = nil
}

func (f *rsFixture) count(verb, kind string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c.verb == verb && c.kind == kind {
			n++
		}
	}
	return n
}

// writes counts create, update, patch and delete calls of any kind.
func (f *rsFixture) writes() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c.verb != "get" && c.verb != "list" {
			n++
		}
	}
	return n
}

// reconcile mimics production, where every TtReplicaset reconcile builds a
// fresh Reconciler and so starts with an empty delete budget.
func (f *rsFixture) reconcile() error {
	f.r.BeginWorkloadsPass()
	return f.r.ReconcileReplicaset(context.Background(), f.rw)
}

func (f *rsFixture) mustReconcile() {
	f.t.Helper()
	if err := f.reconcile(); err != nil {
		f.t.Fatalf("reconcile: %v", err)
	}
}

// setReady fakes the kubelet: every pod reports Running and Ready, or not.
func (f *rsFixture) setReady(ready bool) {
	f.t.Helper()
	for _, n := range f.podNames() {
		p := f.pod(n)
		status, phase := corev1.ConditionFalse, corev1.PodPending
		if ready {
			status, phase = corev1.ConditionTrue, corev1.PodRunning
		}
		p.Status.Phase = phase
		p.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodReady, Status: status}}
		if err := f.c.Status().Update(context.Background(), p); err != nil {
			f.t.Fatal(err)
		}
	}
}

func (f *rsFixture) pod(name string) *corev1.Pod {
	f.t.Helper()
	p := &corev1.Pod{}
	if err := f.c.Get(context.Background(), types.NamespacedName{Namespace: rsNamespace, Name: name}, p); err != nil {
		f.t.Fatalf("get pod %s: %v", name, err)
	}
	return p
}

func (f *rsFixture) pvc(name string) *corev1.PersistentVolumeClaim {
	f.t.Helper()
	p := &corev1.PersistentVolumeClaim{}
	if err := f.c.Get(context.Background(), types.NamespacedName{Namespace: rsNamespace, Name: name}, p); err != nil {
		f.t.Fatalf("get pvc %s: %v", name, err)
	}
	return p
}

func (f *rsFixture) hasObject(obj client.Object, name string) bool {
	f.t.Helper()
	err := f.c.Get(context.Background(), types.NamespacedName{Namespace: rsNamespace, Name: name}, obj)
	if err == nil {
		return true
	}
	if client.IgnoreNotFound(err) != nil {
		f.t.Fatalf("get %s: %v", name, err)
	}
	return false
}

func (f *rsFixture) podNames() []string {
	f.t.Helper()
	var list corev1.PodList
	if err := f.c.List(context.Background(), &list, client.InNamespace(rsNamespace)); err != nil {
		f.t.Fatal(err)
	}
	out := make([]string, 0, len(list.Items))
	for i := range list.Items {
		out = append(out, list.Items[i].Name)
	}
	return out
}

func (f *rsFixture) pvcNames() []string {
	f.t.Helper()
	var list corev1.PersistentVolumeClaimList
	if err := f.c.List(context.Background(), &list, client.InNamespace(rsNamespace)); err != nil {
		f.t.Fatal(err)
	}
	out := make([]string, 0, len(list.Items))
	for i := range list.Items {
		out = append(out, list.Items[i].Name)
	}
	return out
}

// snapshot maps "Kind/name" to resourceVersion for pods, PVCs and Services.
func (f *rsFixture) snapshot() map[string]string {
	f.t.Helper()
	ctx := context.Background()
	out := map[string]string{}
	var pods corev1.PodList
	var pvcs corev1.PersistentVolumeClaimList
	var svcs corev1.ServiceList
	if err := f.c.List(ctx, &pods); err != nil {
		f.t.Fatal(err)
	}
	if err := f.c.List(ctx, &pvcs); err != nil {
		f.t.Fatal(err)
	}
	if err := f.c.List(ctx, &svcs); err != nil {
		f.t.Fatal(err)
	}
	for i := range pods.Items {
		out["Pod/"+pods.Items[i].Name] = pods.Items[i].ResourceVersion
	}
	for i := range pvcs.Items {
		out["PVC/"+pvcs.Items[i].Name] = pvcs.Items[i].ResourceVersion
	}
	for i := range svcs.Items {
		out["Service/"+svcs.Items[i].Name] = svcs.Items[i].ResourceVersion
	}
	return out
}

func rsAppContainer(t *testing.T, pod *corev1.Pod) *corev1.Container {
	t.Helper()
	for i := range pod.Spec.Containers {
		if pod.Spec.Containers[i].Name == "tarantool" {
			return &pod.Spec.Containers[i]
		}
	}
	t.Fatalf("pod %s has no tarantool container", pod.Name)
	return nil
}

func rsEnvByName(c *corev1.Container) map[string]corev1.EnvVar {
	out := map[string]corev1.EnvVar{}
	for _, e := range c.Env {
		out[e.Name] = e
	}
	return out
}

func rsVolume(pod *corev1.Pod, name string) *corev1.Volume {
	for i := range pod.Spec.Volumes {
		if pod.Spec.Volumes[i].Name == name {
			return &pod.Spec.Volumes[i]
		}
	}
	return nil
}

func rsMount(c *corev1.Container, name string) *corev1.VolumeMount {
	for i := range c.VolumeMounts {
		if c.VolumeMounts[i].Name == name {
			return &c.VolumeMounts[i]
		}
	}
	return nil
}

func rsRequireControlledBy(t *testing.T, obj metav1.Object, owner metav1.Object) {
	t.Helper()
	ref := metav1.GetControllerOf(obj)
	if ref == nil {
		t.Fatalf("%s has no controller reference", obj.GetName())
	}
	if ref.UID != owner.GetUID() || ref.Name != owner.GetName() || ref.Kind != "ConfigMap" {
		t.Fatalf("%s controller ref = %+v, want owner %s/%s", obj.GetName(), ref, owner.GetName(), owner.GetUID())
	}
}

func rsRequireQty(t *testing.T, got resource.Quantity, want string) {
	t.Helper()
	w := resource.MustParse(want)
	if got.Cmp(w) != 0 {
		t.Fatalf("quantity = %s, want %s", got.String(), want)
	}
}

func rsSecret(name string, data map[string][]byte) *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: rsNamespace},
		Data:       data,
	}
}

func rsUnusablePVC(name string, annotated bool, phase corev1.PersistentVolumeClaimPhase) *corev1.PersistentVolumeClaim {
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: rsNamespace},
		Status:     corev1.PersistentVolumeClaimStatus{Phase: phase},
	}
	if annotated {
		pvc.Annotations = map[string]string{meta.AnnotationPVCUnusable: "true"}
	}
	return pvc
}

func TestReplicaOrdinals(t *testing.T) {
	t.Parallel()
	cases := []struct {
		replicas int
		want     []int
	}{
		{replicas: -1, want: nil},
		{replicas: 0, want: nil},
		{replicas: 1, want: []int{0}},
		{replicas: 2, want: []int{1, 0}},
		{replicas: 4, want: []int{1, 2, 3, 0}},
	}
	for _, tc := range cases {
		got := replicaOrdinals(tc.replicas)
		if !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("replicaOrdinals(%d) = %v, want %v", tc.replicas, got, tc.want)
		}
	}
}

func TestReconcileReplicaset_RejectsBadInput(t *testing.T) {
	t.Parallel()
	h := testHandle()
	owner := rsOwner()
	scheme := testScheme(t)
	c := fake.NewClientBuilder().WithScheme(scheme).Build()
	good := &Reconciler{Client: c, Scheme: scheme}
	valid := ReplicasetWorkload{Cluster: h, Owner: owner, Name: rsName, Replicas: 1, Role: RoleStorage}

	cases := []struct {
		name string
		r    *Reconciler
		rw   func(ReplicasetWorkload) ReplicasetWorkload
		want string
	}{
		{
			name: "nil receiver",
			r:    nil,
			rw:   func(rw ReplicasetWorkload) ReplicasetWorkload { return rw },
			want: "reconcile replicaset: cluster, owner required",
		},
		{
			name: "missing cluster",
			r:    good,
			rw:   func(rw ReplicasetWorkload) ReplicasetWorkload { rw.Cluster = nil; return rw },
			want: "reconcile replicaset: cluster, owner required",
		},
		{
			name: "missing owner",
			r:    good,
			rw:   func(rw ReplicasetWorkload) ReplicasetWorkload { rw.Owner = nil; return rw },
			want: "reconcile replicaset: cluster, owner required",
		},
		{
			name: "empty name",
			r:    good,
			rw:   func(rw ReplicasetWorkload) ReplicasetWorkload { rw.Name = ""; return rw },
			want: "reconcile replicaset: invalid name/replicas",
		},
		{
			name: "negative replicas",
			r:    good,
			rw:   func(rw ReplicasetWorkload) ReplicasetWorkload { rw.Replicas = -1; return rw },
			want: "reconcile replicaset: invalid name/replicas",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.r.ReconcileReplicaset(context.Background(), tc.rw(valid))
			if err == nil || err.Error() != tc.want {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestReconcileReplicaset_StoragePodsCreated(t *testing.T) {
	t.Parallel()
	for _, replicas := range []int32{1, 2} {
		t.Run(fmt.Sprintf("%d replicas", replicas), func(t *testing.T) {
			t.Parallel()
			h := testHandle()
			h.Plat.Images.App = "reg/tdb:3.2.0"
			f := newRSFixture(t, h, RoleStorage, replicas)
			f.mustReconcile()

			if got := len(f.podNames()); got != int(replicas) {
				t.Fatalf("pods = %v, want %d", f.podNames(), replicas)
			}
			for ord := 0; ord < int(replicas); ord++ {
				name := fmt.Sprintf("%s-%d", rsName, ord)
				pod := f.pod(name)
				wantRole := meta.VShardRoleReplica
				if ord == 0 {
					wantRole = meta.VShardRolePrimary
				}
				wantLabels := map[string]string{
					meta.AppNameKey:      meta.AppNameVal,
					meta.InstanceKey:     "demo",
					LabelRole:            RoleStorage,
					LabelShard:           rsName,
					LabelReplica:         strconv.Itoa(ord),
					meta.LabelVShardRole: wantRole,
				}
				if !reflect.DeepEqual(pod.Labels, wantLabels) {
					t.Fatalf("%s labels = %v, want %v", name, pod.Labels, wantLabels)
				}
				rsRequireControlledBy(t, pod, f.owner)
				if pod.Spec.Hostname != name || pod.Spec.Subdomain != rsName {
					t.Fatalf("%s hostname/subdomain = %q/%q", name, pod.Spec.Hostname, pod.Spec.Subdomain)
				}
				if len(pod.Spec.Containers) != 1 {
					t.Fatalf("%s containers = %d, want 1", name, len(pod.Spec.Containers))
				}
				app := rsAppContainer(t, pod)
				if app.Image != "reg/tdb:3.2.0" {
					t.Fatalf("%s image = %q", name, app.Image)
				}
				if len(app.Ports) != 2 || app.Ports[0].Name != "iproto" || app.Ports[0].ContainerPort != DefaultAppPort ||
					app.Ports[1].Name != "metrics" || app.Ports[1].ContainerPort != DefaultMetricsPort {
					t.Fatalf("%s ports = %+v", name, app.Ports)
				}
				if pod.Spec.SecurityContext == nil || pod.Spec.SecurityContext.FSGroup == nil ||
					*pod.Spec.SecurityContext.FSGroup != DefaultAppFSGroup {
					t.Fatalf("%s securityContext = %+v, want fsGroup %d", name, pod.Spec.SecurityContext, DefaultAppFSGroup)
				}
				if pod.Annotations[AnnotationInstanceWorkloadsFP] == "" {
					t.Fatalf("%s missing workloads fingerprint annotation", name)
				}
			}
		})
	}
}

func TestReconcileReplicaset_DefaultImage(t *testing.T) {
	t.Parallel()
	f := newRSFixture(t, testHandle(), RoleStorage, 1)
	f.mustReconcile()
	if got := rsAppContainer(t, f.pod("rs-a-0")).Image; got != DefaultImage {
		t.Fatalf("image = %q, want default %q", got, DefaultImage)
	}
}

func TestReconcileReplicaset_ZeroReplicasCreatesOnlyService(t *testing.T) {
	t.Parallel()
	f := newRSFixture(t, testHandle(), RoleStorage, 0)
	f.mustReconcile()
	if names := f.podNames(); len(names) != 0 {
		t.Fatalf("pods = %v, want none", names)
	}
	if names := f.pvcNames(); len(names) != 0 {
		t.Fatalf("pvcs = %v, want none", names)
	}
	if !f.hasObject(&corev1.Service{}, rsName) {
		t.Fatal("headless service should exist")
	}
}

func TestReconcileReplicaset_DataPVC(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		persistence ReplicasetPersistence
		wantSize    string
		wantClass   string
	}{
		{name: "cluster defaults", wantSize: "8Gi", wantClass: "standard"},
		{
			name:        "replicaset override",
			persistence: ReplicasetPersistence{DataSize: "20Gi", DataStorageClass: "fast"},
			wantSize:    "20Gi",
			wantClass:   "fast",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newRSFixture(t, testHandle(), RoleStorage, 2)
			f.rw.Persistence = tc.persistence
			f.mustReconcile()

			if got := f.pvcNames(); len(got) != 2 {
				t.Fatalf("pvcs = %v, want 2 data PVCs", got)
			}
			for _, pod := range []string{"rs-a-0", "rs-a-1"} {
				pvc := f.pvc("data-" + pod)
				rsRequireControlledBy(t, pvc, f.owner)
				rsRequireQty(t, pvc.Spec.Resources.Requests[corev1.ResourceStorage], tc.wantSize)
				if pvc.Spec.StorageClassName == nil || *pvc.Spec.StorageClassName != tc.wantClass {
					t.Fatalf("%s storageClass = %v, want %s", pvc.Name, pvc.Spec.StorageClassName, tc.wantClass)
				}
				if !reflect.DeepEqual(pvc.Spec.AccessModes, []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce}) {
					t.Fatalf("%s accessModes = %v", pvc.Name, pvc.Spec.AccessModes)
				}
				wantLabels := map[string]string{
					meta.AppNameKey:  meta.AppNameVal,
					meta.InstanceKey: "demo",
					LabelRole:        RoleStorage,
					LabelShard:       rsName,
					LabelReplica:     pod,
				}
				if !reflect.DeepEqual(pvc.Labels, wantLabels) {
					t.Fatalf("%s labels = %v, want %v", pvc.Name, pvc.Labels, wantLabels)
				}

				p := f.pod(pod)
				vol := rsVolume(p, "data")
				if vol == nil || vol.PersistentVolumeClaim == nil || vol.PersistentVolumeClaim.ClaimName != "data-"+pod {
					t.Fatalf("%s data volume = %+v", pod, vol)
				}
				m := rsMount(rsAppContainer(t, p), "data")
				if m == nil || m.MountPath != "/data" {
					t.Fatalf("%s data mount = %+v", pod, m)
				}
				if rsVolume(p, "wal") != nil {
					t.Fatalf("%s has wal volume without WAL enabled", pod)
				}
			}
		})
	}
}

func TestReconcileReplicaset_WalPVC(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		setup func(f *rsFixture)
	}{
		{name: "enabled on replicaset", setup: func(f *rsFixture) { f.rw.Persistence.WalEnabled = true }},
		{name: "enabled on cluster", setup: func(f *rsFixture) { f.h.Plat.Persistence.WALEnabled = true }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newRSFixture(t, testHandle(), RoleStorage, 2)
			f.rw.Persistence.WalSize = "3Gi"
			tc.setup(f)
			f.mustReconcile()

			if got := len(f.pvcNames()); got != 4 {
				t.Fatalf("pvcs = %v, want data and wal for 2 pods", f.pvcNames())
			}
			for _, pod := range []string{"rs-a-0", "rs-a-1"} {
				wal := f.pvc("wal-" + pod)
				rsRequireControlledBy(t, wal, f.owner)
				rsRequireQty(t, wal.Spec.Resources.Requests[corev1.ResourceStorage], "3Gi")
				if wal.Labels[LabelReplica] != pod || wal.Labels[LabelRole] != RoleStorage || wal.Labels[LabelShard] != rsName {
					t.Fatalf("%s labels = %v", wal.Name, wal.Labels)
				}
				// The data PVC keeps its own size.
				rsRequireQty(t, f.pvc("data-" + pod).Spec.Resources.Requests[corev1.ResourceStorage], "8Gi")

				p := f.pod(pod)
				vol := rsVolume(p, "wal")
				if vol == nil || vol.PersistentVolumeClaim == nil || vol.PersistentVolumeClaim.ClaimName != "wal-"+pod {
					t.Fatalf("%s wal volume = %+v", pod, vol)
				}
				app := rsAppContainer(t, p)
				if m := rsMount(app, "wal"); m == nil || m.MountPath != "/wal" {
					t.Fatalf("%s wal mount = %+v", pod, m)
				}
				if m := rsMount(app, "data"); m == nil || m.MountPath != "/data" {
					t.Fatalf("%s data mount = %+v", pod, m)
				}
				env := rsEnvByName(app)
				if env["TT_MEMTX_DIR"].Value != "/data" || env["TT_WAL_DIR"].Value != "/wal" {
					t.Fatalf("%s memtx/wal env = %q/%q", pod, env["TT_MEMTX_DIR"].Value, env["TT_WAL_DIR"].Value)
				}
			}
		})
	}
}

func TestReconcileReplicaset_WalStorageClassFallback(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		rw        ReplicasetPersistence
		clusterWC string
		want      string
	}{
		{
			name: "replicaset wal class wins",
			rw:   ReplicasetPersistence{WalStorageClass: "wal-fast", DataStorageClass: "data-fast"},
			want: "wal-fast",
		},
		{
			name: "falls back to replicaset data class",
			rw:   ReplicasetPersistence{DataStorageClass: "data-fast"},
			want: "data-fast",
		},
		{
			// An explicit WAL class at any level beats an inherited data class.
			name:      "cluster wal class beats replicaset data class",
			rw:        ReplicasetPersistence{DataStorageClass: "data-fast"},
			clusterWC: "cluster-wal",
			want:      "cluster-wal",
		},
		{
			name:      "falls back to cluster wal class",
			clusterWC: "cluster-wal",
			want:      "cluster-wal",
		},
		{
			name: "falls back to cluster storage class",
			want: "standard",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := testHandle()
			h.Plat.Persistence.WALStorageClass = tc.clusterWC
			f := newRSFixture(t, h, RoleStorage, 1)
			f.rw.Persistence = tc.rw
			f.rw.Persistence.WalEnabled = true
			f.mustReconcile()

			wal := f.pvc("wal-rs-a-0")
			if wal.Spec.StorageClassName == nil || *wal.Spec.StorageClassName != tc.want {
				t.Fatalf("wal storageClass = %v, want %s", wal.Spec.StorageClassName, tc.want)
			}
		})
	}
}

func TestReconcileReplicaset_WalSizeFallback(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		walSize   string
		dataSize  string
		clusterWS string
		want      string
	}{
		{name: "replicaset wal size wins", walSize: "5Gi", clusterWS: "6Gi", want: "5Gi"},
		{name: "cluster wal size", clusterWS: "6Gi", want: "6Gi"},
		{name: "replicaset data size", dataSize: "20Gi", want: "20Gi"},
		{name: "cluster wal size beats replicaset data size", dataSize: "20Gi", clusterWS: "6Gi", want: "6Gi"},
		{name: "cluster data size", want: "8Gi"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := testHandle()
			h.Plat.Persistence.WALSize = tc.clusterWS
			f := newRSFixture(t, h, RoleStorage, 1)
			f.rw.Persistence = ReplicasetPersistence{WalEnabled: true, WalSize: tc.walSize, DataSize: tc.dataSize}
			f.mustReconcile()
			rsRequireQty(t, f.pvc("wal-rs-a-0").Spec.Resources.Requests[corev1.ResourceStorage], tc.want)
		})
	}
}

func TestReconcileReplicaset_UnusablePVCBlocksPod(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		wal  bool
		pvc  *corev1.PersistentVolumeClaim
	}{
		{name: "data annotated", pvc: rsUnusablePVC("data-rs-a-0", true, corev1.ClaimBound)},
		{name: "data lost", pvc: rsUnusablePVC("data-rs-a-0", false, corev1.ClaimLost)},
		{name: "wal annotated", wal: true, pvc: rsUnusablePVC("wal-rs-a-0", true, corev1.ClaimBound)},
		{name: "wal lost", wal: true, pvc: rsUnusablePVC("wal-rs-a-0", false, corev1.ClaimLost)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newRSFixture(t, testHandle(), RoleStorage, 1, tc.pvc)
			f.rw.Persistence.WalEnabled = tc.wal
			err := f.reconcile()
			if err == nil {
				t.Fatal("want error for unusable PVC")
			}
			if want := "pvc " + tc.pvc.Name + " is unusable"; !strings.Contains(err.Error(), want) {
				t.Fatalf("err = %q, want it to contain %q", err.Error(), want)
			}
			if names := f.podNames(); len(names) != 0 {
				t.Fatalf("pods = %v, want none", names)
			}
		})
	}
}

func TestReconcileReplicaset_HealthyPVCReused(t *testing.T) {
	t.Parallel()
	class := "other-class"
	existing := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "data-rs-a-0",
			Namespace: rsNamespace,
			Labels:    map[string]string{"keep": "me"},
		},
		Spec: corev1.PersistentVolumeClaimSpec{
			StorageClassName: &class,
			AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			Resources: corev1.VolumeResourceRequirements{
				Requests: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("1Gi")},
			},
		},
		Status: corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimBound},
	}
	f := newRSFixture(t, testHandle(), RoleStorage, 1, existing)
	before := f.pvc("data-rs-a-0")
	f.resetCalls()
	f.mustReconcile()

	if n := f.count("create", "PersistentVolumeClaim") + f.count("update", "PersistentVolumeClaim") +
		f.count("patch", "PersistentVolumeClaim") + f.count("delete", "PersistentVolumeClaim"); n != 0 {
		t.Fatalf("PVC writes = %d, want 0", n)
	}
	after := f.pvc("data-rs-a-0")
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("pvc changed:\nbefore %+v\nafter  %+v", before, after)
	}
	vol := rsVolume(f.pod("rs-a-0"), "data")
	if vol == nil || vol.PersistentVolumeClaim == nil || vol.PersistentVolumeClaim.ClaimName != "data-rs-a-0" {
		t.Fatalf("pod does not mount the existing PVC: %+v", vol)
	}
}

func TestReconcileReplicaset_InvalidPVCSpec(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		setup func(f *rsFixture)
	}{
		{name: "unparsable size", setup: func(f *rsFixture) { f.rw.Persistence.DataSize = "lots" }},
		{name: "no storage class anywhere", setup: func(f *rsFixture) { f.h.Plat.Persistence.StorageClassName = "" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newRSFixture(t, testHandle(), RoleStorage, 1)
			tc.setup(f)
			if err := f.reconcile(); err == nil {
				t.Fatal("want error")
			}
			if names := f.podNames(); len(names) != 0 {
				t.Fatalf("pods = %v, want none", names)
			}
			if names := f.pvcNames(); len(names) != 0 {
				t.Fatalf("pvcs = %v, want none", names)
			}
		})
	}
}

func TestReconcileReplicaset_StorageEnv(t *testing.T) {
	t.Parallel()
	f := newRSFixture(t, testHandle(), RoleStorage, 2)
	f.mustReconcile()

	for _, name := range []string{"rs-a-0", "rs-a-1"} {
		app := rsAppContainer(t, f.pod(name))
		env := rsEnvByName(app)
		if env["TT_INSTANCE_NAME"].Value != name {
			t.Fatalf("%s TT_INSTANCE_NAME = %q", name, env["TT_INSTANCE_NAME"].Value)
		}
		if env["TT_MEMTX_DIR"].Value != "/data" || env["TT_WAL_DIR"].Value != "/data" {
			t.Fatalf("%s memtx/wal = %q/%q, want /data for both", name, env["TT_MEMTX_DIR"].Value, env["TT_WAL_DIR"].Value)
		}
		for _, cred := range []string{"TT_CLIENT_CRED", "TT_ADMIN_CRED"} {
			ref := env[cred].ValueFrom
			if ref == nil || ref.SecretKeyRef == nil ||
				ref.SecretKeyRef.Name != "platform-client" || ref.SecretKeyRef.Key != "password" {
				t.Fatalf("%s %s = %+v, want secretKeyRef platform-client/password", name, cred, env[cred])
			}
		}
		if _, ok := env["TT_SERVICE_STRING"]; ok {
			t.Fatalf("%s storage pod must not set TT_SERVICE_STRING", name)
		}
		if _, ok := env["POD_IP"]; ok {
			t.Fatalf("%s POD_IP set without an instance manager image", name)
		}
		if _, ok := env["TT_CONFIG"]; ok {
			t.Fatalf("%s TT_CONFIG set without file config", name)
		}
	}
}

func TestReconcileReplicaset_ExtraUserCredentialEnv(t *testing.T) {
	t.Parallel()
	h := testHandle()
	h.Plat.Credentials.ExtraUsers = append(h.Plat.Credentials.ExtraUsers, sdktypes.CredentialUser{
		Name: "metrics", PasswordSecretName: "metrics-secret", PasswordSecretKey: "pw",
	})
	f := newRSFixture(t, h, RoleStorage, 1)
	f.mustReconcile()

	var found *corev1.EnvVar
	for _, e := range rsAppContainer(t, f.pod("rs-a-0")).Env {
		if e.ValueFrom != nil && e.ValueFrom.SecretKeyRef != nil && e.ValueFrom.SecretKeyRef.Name == "metrics-secret" {
			found = &e
		}
	}
	if found == nil || found.ValueFrom.SecretKeyRef.Key != "pw" {
		t.Fatalf("extra user env not found: %+v", rsAppContainer(t, f.pod("rs-a-0")).Env)
	}
}

func TestReconcileReplicaset_FileConfig(t *testing.T) {
	t.Parallel()
	h := testHandle()
	h.Config.Publish.Mode = "file"
	f := newRSFixture(t, h, RoleStorage, 1)
	f.mustReconcile()

	pod := f.pod("rs-a-0")
	app := rsAppContainer(t, pod)
	if got := rsEnvByName(app)["TT_CONFIG"].Value; got != "/etc/tarantool/config.yml" {
		t.Fatalf("TT_CONFIG = %q", got)
	}
	vol := rsVolume(pod, "cluster-config")
	if vol == nil || vol.ConfigMap == nil || vol.ConfigMap.Name == "" {
		t.Fatalf("cluster-config volume = %+v", vol)
	}
	m := rsMount(app, "cluster-config")
	if m == nil || m.MountPath != "/etc/tarantool" || !m.ReadOnly {
		t.Fatalf("cluster-config mount = %+v", m)
	}
}

func TestReconcileReplicaset_InstanceManager(t *testing.T) {
	t.Parallel()
	t.Run("configured", func(t *testing.T) {
		t.Parallel()
		f := newRSFixture(t, testHandle(), RoleStorage, 1)
		f.r.DefaultInstanceManagerImage = " reg/im:1 "
		f.mustReconcile()

		pod := f.pod("rs-a-0")
		var init *corev1.Container
		for i := range pod.Spec.InitContainers {
			if pod.Spec.InitContainers[i].Name == "install-tarantool-im" {
				init = &pod.Spec.InitContainers[i]
			}
		}
		if init == nil || init.Image != "reg/im:1" || !reflect.DeepEqual(init.Command, []string{"cp", "/tarantool-im", "/im/tarantool-im"}) {
			t.Fatalf("init container = %+v", init)
		}
		if v := rsVolume(pod, "tarantool-im"); v == nil || v.EmptyDir == nil {
			t.Fatalf("tarantool-im volume = %+v", v)
		}
		app := rsAppContainer(t, pod)
		if m := rsMount(app, "tarantool-im"); m == nil || m.MountPath != "/im" {
			t.Fatalf("tarantool-im mount = %+v", m)
		}
		wantCmd := []string{
			"/im/tarantool-im", "--probe-addr", ":8083", "--iproto-addr", "auto",
			"--role-interval", "5s", "--", defaultIMChild,
		}
		if !reflect.DeepEqual(app.Command, wantCmd) {
			t.Fatalf("command = %v, want %v", app.Command, wantCmd)
		}
		podIP := rsEnvByName(app)["POD_IP"]
		if podIP.ValueFrom == nil || podIP.ValueFrom.FieldRef == nil || podIP.ValueFrom.FieldRef.FieldPath != "status.podIP" {
			t.Fatalf("POD_IP = %+v", podIP)
		}
		if app.ReadinessProbe == nil || app.ReadinessProbe.HTTPGet == nil ||
			app.ReadinessProbe.HTTPGet.Path != "/readyz" || app.ReadinessProbe.HTTPGet.Port.IntValue() != 8083 {
			t.Fatalf("readiness = %+v", app.ReadinessProbe)
		}
		if app.LivenessProbe == nil || app.LivenessProbe.HTTPGet == nil ||
			app.LivenessProbe.HTTPGet.Path != "/healthz" || app.LivenessProbe.HTTPGet.Port.IntValue() != 8083 {
			t.Fatalf("liveness = %+v", app.LivenessProbe)
		}
		found := false
		for _, p := range app.Ports {
			if p.Name == "im-probe" && p.ContainerPort == 8083 {
				found = true
			}
		}
		if !found {
			t.Fatalf("im-probe port missing: %+v", app.Ports)
		}
	})
	t.Run("not configured", func(t *testing.T) {
		t.Parallel()
		f := newRSFixture(t, testHandle(), RoleStorage, 1)
		f.mustReconcile()

		pod := f.pod("rs-a-0")
		if len(pod.Spec.InitContainers) != 0 || rsVolume(pod, "tarantool-im") != nil {
			t.Fatalf("instance manager wiring present without image: %+v", pod.Spec.InitContainers)
		}
		app := rsAppContainer(t, pod)
		if len(app.Command) != 0 {
			t.Fatalf("command = %v, want none", app.Command)
		}
		if app.ReadinessProbe == nil || app.ReadinessProbe.HTTPGet == nil ||
			app.ReadinessProbe.HTTPGet.Path != "/metrics" || app.ReadinessProbe.HTTPGet.Port.IntValue() != int(DefaultMetricsPort) {
			t.Fatalf("readiness = %+v", app.ReadinessProbe)
		}
		if app.LivenessProbe == nil || app.LivenessProbe.HTTPGet == nil ||
			app.LivenessProbe.HTTPGet.Path != "/metrics" || app.LivenessProbe.HTTPGet.Port.IntValue() != int(DefaultMetricsPort) {
			t.Fatalf("liveness = %+v", app.LivenessProbe)
		}
	})
}
