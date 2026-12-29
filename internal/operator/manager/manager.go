// Package manager runs the lifecycle operator (TDB + multi-CR controllers).
package manager

import (
	"context"
	"crypto/tls"
	"flag"
	"fmt"
	"os"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	"sigs.k8s.io/controller-runtime/pkg/metrics/filters"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	tarantooladapt "tarantool-operator/operators/tarantool/adapt"
	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
	"tarantool-operator/operators/tarantool/controller"
	tarantoolwebhook "tarantool-operator/operators/tarantool/webhook"
	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	ttcontroller "tarantool-operator/operators/tt/controller"
	ttwebhook "tarantool-operator/operators/tt/webhook"
)

var (
	scheme   = runtime.NewScheme()
	setupLog = ctrl.Log.WithName("setup")
)

func init() {
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(tarantoolv1alpha1.AddToScheme(scheme))
	utilruntime.Must(ttv2alpha1.AddToScheme(scheme))
}

// Config holds optional manager settings. The zero value is valid.
type Config struct{}

type managerFlags struct {
	metricsAddr, probeAddr, jobsImage, imImage, secretNamespaces    string
	secureMetrics, enableHTTP2, enableLeaderElection, enableWebhook bool
	maxConcurrent                                                   int
	zapOpts                                                         zap.Options
}

// Run starts the lifecycle operator manager process.
func Run(_ Config) {
	f := parseManagerFlags()
	ctrl.SetLogger(zap.New(zap.UseFlagOptions(&f.zapOpts)))

	mgr, err := newManager(f)
	if err != nil {
		setupLog.Error(err, "unable to start manager")
		os.Exit(1)
	}
	ctx := ctrl.SetupSignalHandler()
	if err := setupReconciler(ctx, mgr, f); err != nil {
		setupLog.Error(err, "unable to create controllers")
		os.Exit(1)
	}
	if f.enableWebhook {
		registerWebhooks(mgr)
	}
	if err := mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		setupLog.Error(err, "unable to set up health check")
		os.Exit(1)
	}
	if err := mgr.AddReadyzCheck("readyz", healthz.Ping); err != nil {
		setupLog.Error(err, "unable to set up ready check")
		os.Exit(1)
	}

	setupLog.Info("starting manager", "webhook", f.enableWebhook,
		"metricsSecure", f.secureMetrics, "maxConcurrentReconciles", f.maxConcurrent,
		"instanceManagerImage", f.imImage != "")
	if err := mgr.Start(ctx); err != nil {
		setupLog.Error(err, "problem running manager")
		os.Exit(1)
	}
}

func parseManagerFlags() managerFlags {
	var f managerFlags
	flag.StringVar(&f.metricsAddr, "metrics-bind-address", ":8443",
		"The address the metric endpoint binds to. Use :8443 for HTTPS+authn/authz, or 0 to disable.")
	flag.BoolVar(&f.secureMetrics, "metrics-secure", true,
		"Serve metrics via HTTPS with TokenReview/SubjectAccessReview auth (controller-runtime FilterProvider; not kube-rbac-proxy).")
	flag.BoolVar(&f.enableHTTP2, "enable-http2", false, "Enable HTTP/2 for metrics/webhook servers (disabled by default)")
	flag.StringVar(&f.probeAddr, "health-probe-bind-address", ":8081", "The address the probe endpoint binds to")
	flag.BoolVar(&f.enableLeaderElection, "leader-elect", true, "Enable leader election for controller manager")
	flag.BoolVar(&f.enableWebhook, "webhook-enabled", false, "Enable validating+mutating admission webhook server")
	flag.StringVar(&f.jobsImage, "jobs-image", "", "Default image for tt Jobs (env TARANTOOL_JOBS_IMAGE if flag empty)")
	flag.StringVar(&f.imImage, "instance-manager-image", "",
		"Image containing /tarantool-im for storage/router pods (env TARANTOOL_INSTANCE_MANAGER_IMAGE; chart defaults to operator image).")
	flag.StringVar(&f.secretNamespaces, "secret-namespaces", "",
		"Comma-separated namespaces for Secret informers (must match namespaced Secrets Roles). Empty = all namespaces (requires cluster-wide Secret RBAC).")
	flag.IntVar(&f.maxConcurrent, "max-concurrent-reconciles", 10,
		"Max concurrent TtCluster reconciles (raise for many CRs).")
	f.zapOpts = zap.Options{Development: false}
	f.zapOpts.BindFlags(flag.CommandLine)
	flag.Parse()
	if strings.TrimSpace(f.jobsImage) == "" {
		f.jobsImage = strings.TrimSpace(os.Getenv("TARANTOOL_JOBS_IMAGE"))
	}
	if strings.TrimSpace(f.imImage) == "" {
		f.imImage = strings.TrimSpace(os.Getenv("TARANTOOL_INSTANCE_MANAGER_IMAGE"))
	}
	return f
}

func newManager(f managerFlags) (ctrl.Manager, error) {
	tlsOpts := []func(*tls.Config){}
	if !f.enableHTTP2 {
		tlsOpts = append(tlsOpts, func(c *tls.Config) {
			setupLog.Info("disabling http/2")
			c.NextProtos = []string{"http/1.1"}
		})
	}
	tlsOpts = append(tlsOpts, func(c *tls.Config) { c.MinVersion = tls.VersionTLS12 })

	metricsServerOptions := metricsserver.Options{
		BindAddress:   f.metricsAddr,
		SecureServing: f.secureMetrics,
		TLSOpts:       tlsOpts,
	}
	if f.secureMetrics {
		metricsServerOptions.FilterProvider = filters.WithAuthenticationAndAuthorization
	}

	mgrOpts := ctrl.Options{
		Scheme:                 scheme,
		Metrics:                metricsServerOptions,
		WebhookServer:          webhook.NewServer(webhook.Options{Port: 9443, TLSOpts: tlsOpts}),
		HealthProbeBindAddress: f.probeAddr,
		LeaderElection:         f.enableLeaderElection,
		LeaderElectionID:       "tarantool-operator.tarantool.example.org",
	}
	if nsMap := SecretNamespaceCache(f.secretNamespaces); nsMap != nil {
		mgrOpts.Cache = cache.Options{
			ByObject: map[client.Object]cache.ByObject{
				&corev1.Secret{}: {Namespaces: nsMap},
			},
		}
		setupLog.Info("restricting Secret cache", "namespaces", f.secretNamespaces)
	}
	return ctrl.NewManager(ctrl.GetConfigOrDie(), mgrOpts)
}

func setupReconciler(ctx context.Context, mgr ctrl.Manager, f managerFlags) error {
	if err := ttcontroller.EnsureTtReplicasetClusterIndex(ctx, mgr); err != nil {
		return fmt.Errorf("TtReplicaset index: %w", err)
	}
	wiring := ttcontroller.MergeWiring(ttcontroller.ProductWiring{
		ID:     tarantooladapt.ProductTarantool,
		Wiring: controller.TtClusterWiring(),
	})
	pipeline := ttcontroller.ClusterPipelineRunner{
		Client:                      mgr.GetClient(),
		Scheme:                      mgr.GetScheme(),
		Wiring:                      wiring,
		DefaultJobsImage:            f.jobsImage,
		DefaultInstanceManagerImage: f.imImage,
	}
	if err := (&controller.TarantoolClusterReconciler{
		Client: mgr.GetClient(),
		Scheme: mgr.GetScheme(),
	}).SetupWithManager(ctx, mgr); err != nil {
		return fmt.Errorf("TarantoolCluster: %w", err)
	}
	if err := (&controller.TarantoolStorageReconciler{
		Client: mgr.GetClient(),
		Scheme: mgr.GetScheme(),
	}).SetupWithManager(ctx, mgr); err != nil {
		return fmt.Errorf("TarantoolStorage: %w", err)
	}
	if err := (&controller.TarantoolRoutersReconciler{
		Client: mgr.GetClient(),
		Scheme: mgr.GetScheme(),
	}).SetupWithManager(ctx, mgr); err != nil {
		return fmt.Errorf("TarantoolRouters: %w", err)
	}
	if err := (&controller.TarantoolBackupReconciler{
		OpsReconciler: controller.NewOpsReconciler(mgr, f.jobsImage),
	}).SetupWithManager(ctx, mgr); err != nil {
		return fmt.Errorf("TarantoolBackup: %w", err)
	}
	if err := (&controller.TarantoolRestoreReconciler{
		OpsReconciler: controller.NewOpsReconciler(mgr, f.jobsImage),
	}).SetupWithManager(ctx, mgr); err != nil {
		return fmt.Errorf("TarantoolRestore: %w", err)
	}
	if err := (&ttcontroller.TtClusterReconciler{
		Client:                      mgr.GetClient(),
		Scheme:                      mgr.GetScheme(),
		MaxConcurrentReconciles:     f.maxConcurrent,
		Pipeline:                    pipeline,
		DefaultJobsImage:            f.jobsImage,
		DefaultInstanceManagerImage: f.imImage,
		ManagedProduct:              tarantooladapt.ProductTarantool,
	}).SetupWithManager(ctx, mgr); err != nil {
		return fmt.Errorf("TtCluster: %w", err)
	}
	if err := (&ttcontroller.TtReplicasetReconciler{
		Client:                      mgr.GetClient(),
		Scheme:                      mgr.GetScheme(),
		DefaultInstanceManagerImage: f.imImage,
		ManagedProduct:              tarantooladapt.ProductTarantool,
		Wiring:                      controller.TtReplicasetWiring(),
	}).SetupWithManager(ctx, mgr); err != nil {
		return fmt.Errorf("TtReplicaset: %w", err)
	}
	return nil
}

func registerWebhooks(mgr ctrl.Manager) {
	dec := admission.NewDecoder(mgr.GetScheme())
	cli := mgr.GetClient()
	mgr.GetWebhookServer().Register("/validate-tarantool-example-org-v1alpha1-tarantoolcluster", &admission.Webhook{
		Handler: tarantoolwebhook.NewTarantoolClusterValidator(dec),
	})
	mgr.GetWebhookServer().Register("/validate-tarantool-example-org-v1alpha1-tarantoolstorage", &admission.Webhook{
		Handler: tarantoolwebhook.NewTarantoolStorageValidator(cli, dec),
	})
	mgr.GetWebhookServer().Register("/validate-tarantool-example-org-v1alpha1-tarantoolrouters", &admission.Webhook{
		Handler: tarantoolwebhook.NewTarantoolRoutersValidator(cli, dec),
	})
	mgr.GetWebhookServer().Register("/validate-tarantool-example-org-v2alpha1-ttcluster", &admission.Webhook{
		Handler: ttwebhook.NewTtClusterValidator(dec),
	})
	mgr.GetWebhookServer().Register("/validate-tarantool-example-org-v2alpha1-ttreplicaset", &admission.Webhook{
		Handler: ttwebhook.NewTtReplicasetValidator(cli, dec),
	})
	setupLog.Info("validating webhooks registered")
}

// SecretNamespaceCache builds ByObject namespace map for Secret informers.
// Empty / whitespace-only input → nil (cluster-wide Secret cache).
func SecretNamespaceCache(csv string) map[string]cache.Config {
	csv = strings.TrimSpace(csv)
	if csv == "" {
		return nil
	}
	out := map[string]cache.Config{}
	for _, ns := range strings.Split(csv, ",") {
		ns = strings.TrimSpace(ns)
		if ns == "" {
			continue
		}
		out[ns] = cache.Config{}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
