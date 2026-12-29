package config

import (
	"context"
	"strings"
	"testing"

	"tarantool-operator/pkg/sdk/cluster"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload/meta"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestReplicationFailoverModes(t *testing.T) {
	t.Parallel()
	if replicationFailover(nil) != failoverElection {
		t.Fatal("nil handle")
	}
	h := fixtureHandle("demo", false, 1, 1, 0, 0)
	h.Config.Failover = sdktypes.FailoverManual
	if replicationFailover(h) != "manual" {
		t.Fatal("manual")
	}
	h.Config.Failover = sdktypes.FailoverSupervised
	if replicationFailover(h) != "supervised" {
		t.Fatal("supervised")
	}
	h.Config.Failover = sdktypes.FailoverElection
	if replicationFailover(h) != failoverElection {
		t.Fatal("election")
	}
	h.Config.Failover = "unknown"
	if replicationFailover(h) != failoverElection {
		t.Fatal("default")
	}
}

func TestBootstrapStrategy(t *testing.T) {
	t.Parallel()
	if bootstrapStrategy(nil) != "auto" {
		t.Fatal("nil")
	}
	h := fixtureHandle("demo", false, 1, 1, 0, 0)
	if bootstrapStrategy(h) != "auto" {
		t.Fatal("default auto")
	}
	h.Config.BootstrapStrategy = "config"
	if bootstrapStrategy(h) != "config" {
		t.Fatal("custom")
	}
}

func TestGlobalRestartKnobsFromConfig(t *testing.T) {
	t.Parallel()
	def := globalRestartKnobsFromConfig(nil)
	if def.MemtxMemoryBytes != 256*1024*1024 || def.WalMode != "write" {
		t.Fatal(def)
	}
	h := fixtureHandle("demo", false, 1, 1, 0, 0)
	h.Config.Hierarchy.Global = map[string]any{
		"log":         map[string]any{"level": "debug"},
		"memtx":       map[string]any{"memory": int64(512 << 20)},
		"sharding":    map[string]any{"bucket_count": 1000},
		"snapshot":    map[string]any{"count": 3, "by": map[string]any{"interval": 120}},
		"wal":         map[string]any{"mode": "fsync"},
		"replication": map[string]any{"timeout": 42},
	}
	knobs := globalRestartKnobsFromConfig(h)
	if knobs.LogLevel != "debug" || knobs.WalMode != "fsync" || knobs.MemtxMemoryBytes != 512<<20 {
		t.Fatalf("knobs=%+v", knobs)
	}
	fp := ConfigPublishFingerprint(h)
	if fp == "" {
		t.Fatal("expected publish fingerprint")
	}
}

func TestTLSEnabledAndInstanceDoc(t *testing.T) {
	t.Parallel()
	if TLSEnabled(nil) {
		t.Fatal("nil")
	}
	h := fixtureHandle("demo", false, 1, 1, 0, 0)
	h.Plat.TLS.Enabled = true
	if !TLSEnabled(h) {
		t.Fatal("enabled")
	}
	plain := InstanceDocMap("host:3301", false)
	plainIP, ok := plain["iproto"].(map[string]any)
	if !ok {
		t.Fatal("iproto")
	}
	plainListenSlice, ok := plainIP["listen"].([]any)
	if !ok || len(plainListenSlice) == 0 {
		t.Fatal("listen")
	}
	plainListen, ok := plainListenSlice[0].(map[string]any)
	if !ok {
		t.Fatal("listen entry")
	}
	if plainListen["params"] != nil {
		t.Fatal("no ssl params")
	}
	ssl := InstanceDocMap("host:3301", true)
	sslIP, ok := ssl["iproto"].(map[string]any)
	if !ok {
		t.Fatal("ssl iproto")
	}
	sslListenSlice, ok := sslIP["listen"].([]any)
	if !ok || len(sslListenSlice) == 0 {
		t.Fatal("ssl listen")
	}
	sslListen, ok := sslListenSlice[0].(map[string]any)
	if !ok {
		t.Fatal("ssl listen entry")
	}
	params, ok := sslListen["params"].(map[string]any)
	if !ok || params["transport"] != "ssl" {
		t.Fatal("ssl params")
	}
}

func TestExtraUserHelpers(t *testing.T) {
	t.Parallel()
	h := fixtureHandle("demo", false, 1, 1, 0, 0)
	h.Plat.Credentials.ExtraUsers = []sdktypes.CredentialUser{
		{Name: "client", PasswordSecretName: "skip-client"},
		{Name: "admin", PasswordSecretName: "skip-admin"},
		{Name: "reader", Roles: []string{"read"}, PasswordSecretName: "reader-cred"},
		{Name: "svc.io", PasswordSecretName: "svc-cred"},
		{Name: "", PasswordSecretName: "empty"},
	}
	if !skipExtraCredUser("client", "client") || !skipExtraCredUser("admin", "client") || skipExtraCredUser("reader", "client") {
		t.Fatal("skip rules")
	}
	if got := extraUserPasswordTpl("reader"); got != "{{ context.extra_user_reader_password }}" {
		t.Fatal(got)
	}
	if got := extraUserCredEnv("svc.io"); got != "TT_EXTRA_USER_SVC_IO_CRED" {
		t.Fatal(got)
	}
	names := sortedExtraUserNames(h)
	if len(names) != 5 || names[0] != "" || names[1] != "admin" {
		t.Fatalf("sorted=%v", names)
	}
	doc, err := buildDocumentMap(h, testHooks{bootstrap: true})
	if err != nil {
		t.Fatal(err)
	}
	cfgMap := requireMap(t, doc["config"], "config")
	ctx := requireMap(t, cfgMap["context"], "context")
	readerCtx := requireMap(t, ctx["extra_user_reader_password"], "reader ctx")
	if readerCtx["env"] != "TT_EXTRA_USER_READER_CRED" {
		t.Fatal(ctx)
	}
	creds := requireMap(t, doc["credentials"], "credentials")
	users := requireMap(t, creds["users"], "users")
	reader := requireMap(t, users["reader"], "reader")
	readerRoles, ok := reader["roles"].([]any)
	if !ok || readerRoles[0] != "read" {
		t.Fatal(reader)
	}
}

func TestCredentialEnvAndPodChecks(t *testing.T) {
	t.Parallel()
	h := fixtureHandle("demo", false, 1, 1, 0, 0)
	h.Plat.Credentials.ExtraUsers = []sdktypes.CredentialUser{
		{Name: "reader", PasswordSecretName: "reader-cred", PasswordSecretKey: "pw"},
	}
	env := CredentialEnv(h)
	if len(env) < 3 {
		t.Fatalf("env=%v", env)
	}
	pod := &corev1.Pod{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Env: env}}}}
	if !PodHasCredentialEnv(pod, h) {
		t.Fatal("pod has cred env")
	}
	pod.Spec.Containers[0].Env = env[:2]
	if PodHasCredentialEnv(pod, h) {
		t.Fatal("missing extra user env")
	}
	if len(CredentialEnv(&cluster.Handle{})) != 0 {
		t.Fatal("no ref")
	}
	h.Plat.Credentials.ClientSecretName = ""
	if len(CredentialEnv(h)) != 1 {
		t.Fatal("only extra user")
	}
	pod = &corev1.Pod{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app"}}}}
	if !AppPodNeedsCentralConfigRecreate(pod, h) {
		t.Fatal("missing cred env triggers recreate")
	}
}

func TestBuildDocumentMap_RenderPaths(t *testing.T) {
	t.Parallel()
	h := fixtureHandle("demo", true, 1, 2, 1, 1)
	h.Config.Failover = sdktypes.FailoverSupervised
	h.Config.BootstrapStrategy = "legacy"
	doc, err := buildDocumentMap(h, testHooks{bootstrap: true})
	if err != nil {
		t.Fatal(err)
	}
	rep := requireMap(t, doc["replication"], "replication")
	if rep["failover"] != "supervised" {
		t.Fatal(rep["failover"])
	}
	groups := requireMap(t, doc["groups"], "groups")
	storages := requireMap(t, groups["storages"], "storages")
	storRep := requireMap(t, storages["replication"], "storage replication")
	if storRep["bootstrap_strategy"] != "legacy" {
		t.Fatal(storRep["bootstrap_strategy"])
	}
	routers := requireMap(t, groups["routers"], "routers")
	routerRS, ok := routers["replicasets"].(map[string]any)
	if !ok || len(routerRS) != 1 {
		t.Fatal("routers")
	}
	iproto := requireMap(t, doc["iproto"], "iproto")
	if iproto["ssl"] != nil {
		t.Fatal("tls off")
	}
	h.Plat.TLS.Enabled = true
	doc, err = buildDocumentMap(h, testHooks{})
	if err != nil {
		t.Fatal(err)
	}
	iproto = requireMap(t, doc["iproto"], "iproto")
	if iproto["ssl"] == nil {
		t.Fatal("tls on")
	}
	h.Config.Hierarchy.Groups = map[string]any{
		"storages": map[string]any{"roles": []any{"roles.crud-storage"}},
	}
	yaml := renderConfigYAMLWithHooks(context.Background(), h, testHooks{})
	if !strings.Contains(yaml, "roles.crud-storage") {
		t.Fatalf("%s", yaml)
	}
	h.Config.Hierarchy.Global = map[string]any{"log": map[string]any{"level": "error"}}
	yaml = renderConfigYAML(h)
	if !strings.Contains(yaml, "level: error") {
		t.Fatalf("%s", yaml)
	}
}

func TestParseYAMLMap(t *testing.T) {
	t.Parallel()
	if _, err := parseYAMLMap([]byte(":\n\tbad")); err == nil {
		t.Fatal("invalid yaml")
	}
	h := fixtureHandle("demo", false, 1, 1, 0, 0)
	raw := renderConfigYAML(h)
	doc, err := parseYAMLMap([]byte(raw))
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	logMap := requireMap(t, doc["log"], "log")
	if logMap["level"] != "info" {
		t.Fatalf("level=%q", logMap["level"])
	}
}

func TestResolveJobsImage(t *testing.T) {
	t.Parallel()
	h := fixtureHandle("demo", false, 1, 1, 0, 0)
	if ResolveJobsImage(h, "fallback") != "fallback" {
		t.Fatal("fallback")
	}
	h.Plat.Images.Jobs = "plat-jobs"
	if ResolveJobsImage(h, "fallback") != "plat-jobs" {
		t.Fatal("plat")
	}
	h.Object.SetAnnotations(map[string]string{AnnotationJobsImage: "ann-jobs"})
	if ResolveJobsImage(h, "fallback") != "ann-jobs" {
		t.Fatal("annotation")
	}
}

func boolTrue() *bool { v := true; return &v }

func TestCredentialEnv_SecretKeyDefaultAndExtraPrivileges(t *testing.T) {
	t.Parallel()
	h := fixtureHandle("demo", false, 1, 1, 0, 0)
	h.Plat.Credentials.ClientSecretKey = ""
	h.Plat.Credentials.ExtraUsers = []sdktypes.CredentialUser{
		{Name: "reader", PasswordSecretName: "reader-cred", Privileges: []sdktypes.CredentialPrivilege{{
			Permissions: []string{"read"}, Universe: boolTrue(), Spaces: []string{"users"},
		}}},
		{Name: "client", PasswordSecretName: "skip"},
	}
	env := CredentialEnv(h)
	if len(env) < 3 {
		t.Fatalf("env=%v", env)
	}
	pod := &corev1.Pod{Spec: corev1.PodSpec{Containers: []corev1.Container{{Env: nil}}}}
	if !PodHasCredentialEnv(pod, &cluster.Handle{}) {
		t.Fatal("empty want")
	}
	doc, err := buildDocumentMap(h, testHooks{bootstrap: true})
	if err != nil {
		t.Fatal(err)
	}
	creds := requireMap(t, doc["credentials"], "credentials")
	users := requireMap(t, creds["users"], "users")
	reader := requireMap(t, users["reader"], "reader")
	privSlice, ok := reader["privileges"].([]any)
	if !ok || len(privSlice) == 0 {
		t.Fatal("privileges")
	}
	privs := requireMap(t, privSlice[0], "privilege")
	perms, ok := privs["permissions"].([]any)
	if !ok || perms[0] != "read" {
		t.Fatal(reader)
	}
}

func TestRenderConfigYAMLWithHooks_OverlayMerge(t *testing.T) {
	t.Parallel()
	h := fixtureHandle("demo", false, 1, 1, 0, 0)
	h.Config.Hierarchy.Groups = map[string]any{
		"storages": map[string]any{"roles": []any{"roles.crud-storage"}},
		"routers":  map[string]any{"roles": []any{"roles.router"}},
	}
	raw := renderConfigYAMLWithHooks(context.Background(), h, testHooks{})
	if !strings.Contains(raw, "roles.crud-storage") {
		t.Fatalf("%s", raw)
	}
}

func TestBuildDocumentMap_AugmenterError(t *testing.T) {
	t.Parallel()
	h := fixtureHandle("demo", false, 1, 1, 0, 0)
	h.Augmenter = augmentErrImpl{}
	_, err := buildDocumentMap(h, testHooks{})
	if err == nil {
		t.Fatal("expected augment error")
	}
}

type augmentErrImpl struct{}

func (augmentErrImpl) AugmentConfig(map[string]any) error { return errAugmentFail }

func (augmentErrImpl) FingerprintExtra() string { return "" }

type augmentFailError struct{}

func (augmentFailError) Error() string { return "augment fail" }

var errAugmentFail = augmentFailError{}

type testHooks struct {
	rolesCfg  map[string]any
	bootstrap bool
}

func (h testHooks) RolesCfg() map[string]any {
	if h.rolesCfg != nil {
		return h.rolesCfg
	}
	return MetricsExportRolesCfg()
}
func (h testHooks) ExtraUsers() []sdktypes.CredentialUser { return nil }
func (h testHooks) ShardingRoles(group string) []string {
	switch group {
	case sdktypes.GroupRouters:
		return []string{"router"}
	case sdktypes.GroupStorages:
		return []string{"storage"}
	default:
		return nil
	}
}
func (h testHooks) BootstrapEnabled() bool {
	return h.bootstrap
}
func (testHooks) ProductConfigDefaults() map[string]any { return nil }
func (h testHooks) ConfigFingerprintExtra() string      { return "test" }

// fixtureHandle builds a Kind-free Handle for config unit tests.
func fixtureHandle(name string, routerOn bool, ss, sr, rs, rr int) *cluster.Handle {
	obj := &unstructured.Unstructured{}
	obj.SetGroupVersionKind(metav1.SchemeGroupVersion.WithKind("ConfigMap")) // placeholder identity
	obj.SetName(name)
	obj.SetNamespace("ns")
	obj.SetLabels(map[string]string{meta.InstanceKey: name})
	obj.SetGeneration(1)

	plat := sdktypes.PlatformSpec{
		Topology: sdktypes.TopologySpec{
			StorageShards:   ss,
			StorageReplicas: sr,
			RouterEnabled:   routerOn,
			RouterShards:    rs,
			RouterReplicas:  rr,
		},
		RouterEnabled: routerOn,
		Credentials: sdktypes.CredentialsRuntime{
			ClientUser:       "client",
			ClientSecretName: "client-cred",
			ClientSecretKey:  "password",
		},
	}
	cfg := sdktypes.ConfigDesire{
		BootstrapEnabled:  true,
		BootstrapStrategy: "auto",
		Failover:          sdktypes.FailoverElection,
	}
	hooks := testHooks{bootstrap: true}
	return &cluster.Handle{
		Object:  obj,
		Plat:    plat,
		Config:  cfg,
		Hooks:   hooks,
		Labels:  meta.DefaultLabelScheme(),
		Mutator: sdktypes.NopMutator{},
	}
}

func requireMap(t *testing.T, v any, label string) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("%s: expected map, got %T", label, v)
	}
	return m
}
