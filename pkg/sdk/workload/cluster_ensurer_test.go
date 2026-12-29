package workload

import (
	"context"
	"errors"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	sdktypes "tarantool-operator/pkg/sdk/types"
)

var errClusterBoom = errors.New("boom")

func clusterEnsurerFor(t *testing.T, funcs interceptor.Funcs, objs ...client.Object) (*ClusterEnsurer, client.Client) {
	t.Helper()
	scheme := testScheme(t)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objs...).WithInterceptorFuncs(funcs).Build()
	return &ClusterEnsurer{Reconciler: &Reconciler{Client: c, Scheme: scheme}}, c
}

func TestClusterEnsurer_CreatesClusterWideObjectsOnly(t *testing.T) {
	t.Parallel()
	h := testHandle()
	cred := withClientSecret(h)
	h.Plat.Topology.RouterEnabled, h.Plat.RouterEnabled = false, false
	e, c := clusterEnsurerFor(t, interceptor.Funcs{}, h.Object, cred)
	if err := e.ReconcileAll(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	var sec corev1.Secret
	if err := c.Get(context.Background(), types.NamespacedName{Name: CredentialsSecretName(h), Namespace: "ns"}, &sec); err != nil {
		t.Fatalf("credentials secret: %v", err)
	}
	var pods corev1.PodList
	if err := c.List(context.Background(), &pods, client.InNamespace("ns")); err != nil {
		t.Fatal(err)
	}
	if len(pods.Items) != 0 {
		t.Fatalf("the cluster ensurer must not build pods, got %d", len(pods.Items))
	}
	if e.IsWorkloadsIncomplete() {
		t.Fatal("nothing was deferred")
	}
}

func TestClusterEnsurer_NilReconciler(t *testing.T) {
	t.Parallel()
	var e *ClusterEnsurer
	if err := e.ReconcileAll(context.Background(), testHandle()); err == nil {
		t.Fatal("want an error for a nil ensurer")
	}
	if e.IsWorkloadsIncomplete() {
		t.Fatal("nil ensurer reports nothing deferred")
	}
}

func TestClusterEnsurer_ErrorsNameTheStep(t *testing.T) {
	t.Parallel()
	failCreate := func(match func(client.Object) bool) interceptor.Funcs {
		return interceptor.Funcs{
			Create: func(ctx context.Context, cl client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
				if match(obj) {
					return errClusterBoom
				}
				return cl.Create(ctx, obj, opts...)
			},
		}
	}
	cases := []struct {
		name  string
		funcs interceptor.Funcs
		setup func(h *clusterHandleOpts)
		want  string
	}{
		{
			name:  "credentials",
			funcs: interceptor.Funcs{},
			setup: func(o *clusterHandleOpts) { o.missingClientSecret = true },
			want:  "credentials:",
		},
		{
			name:  "configmap",
			funcs: failCreate(func(o client.Object) bool { _, ok := o.(*corev1.ConfigMap); return ok }),
			want:  "configmap:",
		},
		{
			name:  "pdb",
			funcs: failCreate(func(o client.Object) bool { _, ok := o.(*policyv1.PodDisruptionBudget); return ok }),
			want:  "pdb:",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			opts := &clusterHandleOpts{}
			if tc.setup != nil {
				tc.setup(opts)
			}
			h := testHandle()
			cred := withClientSecret(h)
			h.Plat.Topology.RouterEnabled, h.Plat.RouterEnabled = false, false
			if opts.missingClientSecret {
				h.Plat.Credentials.ClientSecretName = "missing"
				cred = nil
			}
			objs := []client.Object{h.Object}
			if cred != nil {
				objs = append(objs, cred)
			}
			e, _ := clusterEnsurerFor(t, tc.funcs, objs...)
			err := e.ReconcileAll(context.Background(), h)
			if err == nil || !strings.HasPrefix(err.Error(), tc.want) {
				t.Fatalf("err = %v, want prefix %q", err, tc.want)
			}
		})
	}
}

type clusterHandleOpts struct{ missingClientSecret bool }

func TestReconcileManagedServices_RouterAccessAndMetrics(t *testing.T) {
	t.Parallel()
	h := testHandle(withRouter(1, 1, true))
	h.Plat.ManagedServices.Router = sdktypes.ManagedServiceSpec{
		Enabled: true,
		Type:    "LoadBalancer",
		Annotations: map[string]string{
			"service.beta.kubernetes.io/aws-load-balancer-type": "nlb",
		},
	}
	h.Plat.ManagedServices.Metrics = sdktypes.ManagedServiceSpec{Enabled: true, Type: "ClusterIP"}
	e, c := clusterEnsurerFor(t, interceptor.Funcs{}, h.Object)
	ctx := context.Background()
	if err := e.ReconcileManagedServices(ctx, h); err != nil {
		t.Fatal(err)
	}

	var access corev1.Service
	if err := c.Get(ctx, types.NamespacedName{Name: "demo-access", Namespace: "ns"}, &access); err != nil {
		t.Fatal(err)
	}
	if access.Spec.Type != corev1.ServiceTypeLoadBalancer {
		t.Fatalf("access type = %s", access.Spec.Type)
	}
	if access.Annotations["service.beta.kubernetes.io/aws-load-balancer-type"] != "nlb" {
		t.Fatalf("access annotations = %v", access.Annotations)
	}
	var metrics corev1.Service
	if err := c.Get(ctx, types.NamespacedName{Name: "demo-metrics", Namespace: "ns"}, &metrics); err != nil {
		t.Fatal(err)
	}
	if metrics.Spec.Ports[0].Port != DefaultMetricsPort {
		t.Fatalf("metrics port = %d", metrics.Spec.Ports[0].Port)
	}

	h.Plat.ManagedServices.Router.Enabled = false
	h.Plat.ManagedServices.Metrics.Enabled = false
	if err := e.ReconcileManagedServices(ctx, h); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"demo-access", "demo-metrics"} {
		var svc corev1.Service
		if err := c.Get(ctx, types.NamespacedName{Name: name, Namespace: "ns"}, &svc); !apierrors.IsNotFound(err) {
			t.Fatalf("%s should be deleted, got %v", name, err)
		}
	}
}
