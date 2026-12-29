package instance_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/instance"
)

func discoverOwner(gen int64) *corev1.ConfigMap {
	return &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name: "demo", Namespace: "ns", UID: "u1", Generation: gen,
		},
	}
}

func TestDiscoverManager_NotReadyAndAlreadyApplied(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	owner := discoverOwner(3)
	owner.SetAnnotations(map[string]string{instance.AnnotationDiscoverGen: "3"})
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(owner).Build()
	h := &cluster.Handle{Object: owner, Labels: testLabels()}
	m := &instance.DiscoverManager{Client: c, Scheme: scheme}
	res, err := m.Reconcile(context.Background(), h, "jobs:1", false)
	if err != nil || res.Message != "skip discover until ready" {
		t.Fatalf("not ready: %+v err=%v", res, err)
	}
	res, err = m.Reconcile(context.Background(), h, "jobs:1", true)
	if err != nil || res.Message != "discover already applied for generation" {
		t.Fatalf("already applied: %+v err=%v", res, err)
	}
}

func TestDiscoverManager_NoStoragePods(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	owner := discoverOwner(1)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(owner).Build()
	h := &cluster.Handle{Object: owner, Labels: testLabels()}
	res, err := (&instance.DiscoverManager{Client: c, Scheme: scheme}).Reconcile(context.Background(), h, "jobs:1", true)
	if err != nil || res.Message != "no storage pods to discover" {
		t.Fatalf("%+v err=%v", res, err)
	}
}

func TestDiscoverManager_DiscoverListError(t *testing.T) {
	t.Parallel()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	owner := discoverOwner(8)
	boom := fmt.Errorf("discover list boom")
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(owner).
		WithInterceptorFuncs(interceptor.Funcs{
			List: func(ctx context.Context, cl client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				if _, ok := list.(*corev1.PodList); ok {
					return boom
				}
				return cl.List(ctx, list, opts...)
			},
		}).Build()
	h := &cluster.Handle{Object: owner, Labels: testLabels()}
	_, err := (&instance.DiscoverManager{Client: c, Scheme: scheme}).Reconcile(context.Background(), h, "jobs:1", true)
	if !errors.Is(err, boom) {
		t.Fatalf("err=%v", err)
	}
}
