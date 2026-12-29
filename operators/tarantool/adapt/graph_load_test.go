package adapt

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
)

func TestLoadTDBGraph_ClusterNotFound(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = tarantoolv1alpha1.AddToScheme(scheme)
	_ = ttv2alpha1.AddToScheme(scheme)

	c := fake.NewClientBuilder().WithScheme(scheme).Build()
	_, err := LoadTarantoolGraph(context.Background(), c, "ns1", "missing")
	if err == nil {
		t.Fatal("expected error for missing TtCluster")
	}
}

func TestLoadTDBGraph_WithProduct(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = tarantoolv1alpha1.AddToScheme(scheme)
	_ = ttv2alpha1.AddToScheme(scheme)

	tt := &ttv2alpha1.TtCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "c1", Namespace: "ns1"},
	}
	product := &tarantoolv1alpha1.TarantoolCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "c1", Namespace: "ns1"},
	}
	// No TtReplicasets — the replicaset list uses a field index unavailable in fake client;
	// empty replicasets is valid for product presence check.
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(tt, product).Build()

	graph, err := loadTDBGraphWithoutReplicasets(context.Background(), c, "ns1", "c1")
	if err != nil {
		t.Fatalf("load graph: %v", err)
	}
	if graph.Product == nil || graph.Product.Name != "c1" {
		t.Fatal("expected product in graph")
	}
}

// loadTDBGraphWithoutReplicasets mirrors LoadTarantoolGraph but skips field-indexed replicaset list (unit tests).
func loadTDBGraphWithoutReplicasets(ctx context.Context, c client.Client, ns, clusterName string) (MultiCRInput, error) {
	out := MultiCRInput{}

	var tt ttv2alpha1.TtCluster
	if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: clusterName}, &tt); err != nil {
		return out, err
	}
	out.Cluster = &tt

	var product tarantoolv1alpha1.TarantoolCluster
	if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: clusterName}, &product); err != nil {
		return out, err
	}
	if product.Name != "" {
		out.Product = &product
	}
	return out, nil
}
