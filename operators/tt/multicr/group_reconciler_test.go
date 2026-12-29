package multicr

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
	sdknaming "tarantool-operator/pkg/sdk/naming"
)

func productScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := ttv2alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := tarantoolv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	return scheme
}

func TestReconcileStorageGroup_WaitsForTtCluster(t *testing.T) {
	ctx := context.Background()
	storage := &tarantoolv1alpha1.TarantoolStorage{
		ObjectMeta: metav1.ObjectMeta{Name: "storages", Namespace: "ns"},
		Spec: tarantoolv1alpha1.TarantoolStorageSpec{
			ClusterRef:      commonv1.ClusterRef{ClusterName: "c1"},
			StorageTopology: commonv1.StorageTopology{Replicasets: 1, Replicas: 1},
		},
	}
	c := fake.NewClientBuilder().WithScheme(productScheme(t)).WithObjects(storage).Build()

	res, err := ReconcileStorageGroup(ctx, c, productScheme(t), ctrl.Request{
		NamespacedName: client.ObjectKeyFromObject(storage),
	}, storage, PlatformLabels(), testStorageHooks(t))
	if err != nil || !res.Requeue {
		t.Fatalf("requeue: res=%+v err=%v", res, err)
	}
}

func TestReconcileStorageGroup_EnsuresReplicasets(t *testing.T) {
	ctx := context.Background()
	scheme := productScheme(t)
	labels := PlatformLabels()

	storage := &tarantoolv1alpha1.TarantoolStorage{
		ObjectMeta: metav1.ObjectMeta{Name: "storages", Namespace: "ns"},
		Spec: tarantoolv1alpha1.TarantoolStorageSpec{
			ClusterRef:      commonv1.ClusterRef{ClusterName: "c1"},
			StorageTopology: commonv1.StorageTopology{Replicasets: 2, Replicas: 1},
		},
	}
	tt := &ttv2alpha1.TtCluster{ObjectMeta: metav1.ObjectMeta{Name: "c1", Namespace: "ns"}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(tt, storage).Build()

	res, err := ReconcileStorageGroup(ctx, c, scheme, ctrl.Request{
		NamespacedName: client.ObjectKeyFromObject(storage),
	}, storage, labels, testStorageHooks(t))
	if err != nil || res.Requeue {
		t.Fatalf("reconcile: res=%+v err=%v", res, err)
	}

	for i := 1; i <= 2; i++ {
		name := sdknaming.ReplicasetName("storages", i)
		var rs ttv2alpha1.TtReplicaset
		if err := c.Get(ctx, client.ObjectKey{Namespace: "ns", Name: name}, &rs); err != nil {
			t.Fatalf("get %s: %v", name, err)
		}
		if rs.Spec.ClusterName != "c1" || rs.Spec.Group != "storages" || rs.Spec.Replicas != 1 {
			t.Fatalf("%s spec: %+v", name, rs.Spec)
		}
		if rs.Labels[labels.ClusterName] != "c1" || rs.Labels[labels.GroupName] != "storages" {
			t.Fatalf("%s labels: %+v", name, rs.Labels)
		}
	}
}

func TestReconcileRouterGroup_EnsuresReplicas(t *testing.T) {
	ctx := context.Background()
	scheme := productScheme(t)
	labels := PlatformLabels()

	routers := &tarantoolv1alpha1.TarantoolRouters{
		ObjectMeta: metav1.ObjectMeta{Name: "routers", Namespace: "ns"},
		Spec: tarantoolv1alpha1.TarantoolRoutersSpec{
			ClusterRef:   commonv1.ClusterRef{ClusterName: "c1"},
			RoleTopology: commonv1.RoleTopology{Replicas: 2},
		},
	}
	tt := &ttv2alpha1.TtCluster{ObjectMeta: metav1.ObjectMeta{Name: "c1", Namespace: "ns"}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(tt, routers).Build()

	res, err := ReconcileRouterGroup(ctx, c, scheme, ctrl.Request{
		NamespacedName: client.ObjectKeyFromObject(routers),
	}, routers, labels, testRouterHooks(t))
	if err != nil || res.Requeue {
		t.Fatalf("reconcile: res=%+v err=%v", res, err)
	}

	for i := 1; i <= 2; i++ {
		name := sdknaming.ReplicasetName("routers", i)
		var rs ttv2alpha1.TtReplicaset
		if err := c.Get(ctx, client.ObjectKey{Namespace: "ns", Name: name}, &rs); err != nil {
			t.Fatalf("get %s: %v", name, err)
		}
		if rs.Spec.Replicas != 1 {
			t.Fatalf("%s replicas: %d", name, rs.Spec.Replicas)
		}
	}
}

func testStorageHooks(t *testing.T) StorageGroupHooks {
	t.Helper()
	return StorageGroupHooks{
		ClusterName: func(obj client.Object) string {
			storage, ok := ObjectAs[*tarantoolv1alpha1.TarantoolStorage](obj)
			if !ok {
				return ""
			}
			return storage.Spec.ClusterName
		},
		Replicasets: func(obj client.Object) int32 {
			storage, ok := ObjectAs[*tarantoolv1alpha1.TarantoolStorage](obj)
			if !ok {
				return 0
			}
			return storage.Spec.Replicasets
		},
		Replicas: func(obj client.Object) int32 {
			storage, ok := ObjectAs[*tarantoolv1alpha1.TarantoolStorage](obj)
			if !ok {
				return 0
			}
			return storage.Spec.Replicas
		},
		ScaleDownPolicy: func(obj client.Object) commonv1.ScaleDownPolicy {
			storage, ok := ObjectAs[*tarantoolv1alpha1.TarantoolStorage](obj)
			if !ok {
				return ""
			}
			return storage.Spec.ScaleDownPolicy
		},
		ReplicasetSpec: func(group client.Object, rsName string) ttv2alpha1.TtReplicasetSpec {
			s, ok := ObjectAs[*tarantoolv1alpha1.TarantoolStorage](group)
			if !ok {
				return ttv2alpha1.TtReplicasetSpec{}
			}
			return StorageReplicasetSpec(NewGroupReplicasetFields(
				s.Spec.ClusterName, s.Name, s.Spec.Replicas, s.Spec.Config, s.Spec.InstanceConfigs, s.Spec.PodTemplate,
			), rsName, s.Spec.ReplicasetConfigs)
		},
	}
}

func testRouterHooks(t *testing.T) RouterGroupHooks {
	t.Helper()
	return RouterGroupHooks{
		ClusterName: func(obj client.Object) string {
			r, ok := ObjectAs[*tarantoolv1alpha1.TarantoolRouters](obj)
			if !ok {
				return ""
			}
			return r.Spec.ClusterName
		},
		Replicas: func(obj client.Object) int32 {
			r, ok := ObjectAs[*tarantoolv1alpha1.TarantoolRouters](obj)
			if !ok {
				return 0
			}
			return r.Spec.Replicas
		},
		ReplicasetSpec: func(group client.Object, rsName string) ttv2alpha1.TtReplicasetSpec {
			r, ok := ObjectAs[*tarantoolv1alpha1.TarantoolRouters](group)
			if !ok {
				return ttv2alpha1.TtReplicasetSpec{}
			}
			return RouterReplicasetSpec(NewGroupReplicasetFields(
				r.Spec.ClusterName, r.Name, 0, r.Spec.Config, r.Spec.InstanceConfigs, r.Spec.PodTemplate,
			))
		},
	}
}
