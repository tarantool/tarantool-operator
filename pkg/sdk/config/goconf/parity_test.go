package goconf_test

import (
	"context"
	"reflect"
	"testing"

	goconf "github.com/tarantool/go-config/v2"
	"gopkg.in/yaml.v3"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"tarantool-operator/pkg/sdk/cluster"
	sdkconfig "tarantool-operator/pkg/sdk/config"
	sdkgoconf "tarantool-operator/pkg/sdk/config/goconf"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload/meta"
)

// plainTNTHooks mirrors tarantool-sample: router on, empty roles, no vshard sharding.
type plainTNTHooks struct {
	bootstrap bool
}

func (plainTNTHooks) RolesCfg() map[string]any              { return nil }
func (plainTNTHooks) ShardingRoles(string) []string         { return nil }
func (plainTNTHooks) ExtraUsers() []sdktypes.CredentialUser { return nil }
func (h plainTNTHooks) BootstrapEnabled() bool              { return h.bootstrap }
func (plainTNTHooks) ProductConfigDefaults() map[string]any { return nil }
func (plainTNTHooks) ConfigFingerprintExtra() string        { return "plain-tnt" }

func TestParity_TNT1x1_FullYAML(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := tntFixtureHandle()
	hooks := plainTNTHooks{bootstrap: true}

	got, err := sdkconfig.MarshalGoconfYAML(ctx, h, hooks)
	if err != nil {
		t.Fatalf("MarshalGoconfYAML: %v", err)
	}
	root := yamlToMap(t, got)
	if root["groups"] == nil || root["credentials"] == nil {
		t.Fatalf("missing top-level keys: %v", root)
	}
}

func TestParity_TNT1x1_EffectiveStorageInstance(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := tntFixtureHandle()
	hooks := plainTNTHooks{bootstrap: true}

	got, err := sdkconfig.MarshalGoconfYAML(ctx, h, hooks)
	if err != nil {
		t.Fatalf("MarshalGoconfYAML: %v", err)
	}
	legacyInst := instanceSubtree(t, got,
		"groups", "storages", "replicasets", "replicaset-storage-0", "instances", "storages-001-0")

	cfg, err := sdkgoconf.BuildFromMaps(ctx, []sdkgoconf.NamedMap{
		{Name: "defaults", Data: sdkconfig.DefaultGlobalKnobs()},
		{Name: "replication", Data: sdkconfig.CollectReplicationSettings(h)},
		{Name: "context", Data: sdkconfig.CollectConfigContext(h)},
		{Name: "credentials", Data: sdkconfig.CollectCredentials(h)},
		{Name: "iproto-global", Data: sdkconfig.CollectGlobalIproto(h)},
		{Name: "topology", Data: sdkconfig.CollectTopology(h, hooks)},
		{Name: "iproto-instances", Data: sdkconfig.CollectIprotoInstances(h, hooks)},
	}, false)
	if err != nil {
		t.Fatalf("BuildFromMap: %v", err)
	}
	path := goconf.NewKeyPath(
		"groups/storages/replicasets/replicaset-storage-0/instances/storages-001-0",
	)
	effective, err := cfg.Effective(path)
	if err != nil {
		t.Fatalf("Effective: %v", err)
	}
	gotYAML, err := effective.MarshalYAML()
	if err != nil {
		t.Fatalf("MarshalYAML effective: %v", err)
	}
	gotInst := yamlToMap(t, string(gotYAML))
	legacyIP, ok := legacyInst["iproto"].(map[string]any)
	if !ok {
		t.Fatal("legacy instance iproto missing")
	}
	gotIP, ok := gotInst["iproto"].(map[string]any)
	if !ok {
		t.Fatal("effective iproto missing")
	}
	if !reflect.DeepEqual(normalizeYAML(legacyIP["listen"]), normalizeYAML(gotIP["listen"])) {
		t.Fatalf("listen: legacy=%v goconf=%v", legacyIP["listen"], gotIP["listen"])
	}
	legacyAdv, _ := legacyIP["advertise"].(map[string]any)
	gotAdv, _ := gotIP["advertise"].(map[string]any)
	if legacyAdv["client"] != gotAdv["client"] {
		t.Fatalf("advertise.client: legacy=%v goconf=%v", legacyAdv["client"], gotAdv["client"])
	}
	if gotAdv["peer"] == nil || gotAdv["sharding"] == nil {
		t.Fatal("effective should inherit global iproto.advertise peer/sharding login")
	}
	if gotInst["memtx"] == nil {
		t.Fatal("effective should inherit global memtx")
	}
}

func tntFixtureHandle() *cluster.Handle {
	obj := &unstructured.Unstructured{}
	obj.SetGroupVersionKind(corev1.SchemeGroupVersion.WithKind("ConfigMap"))
	obj.SetName("tnt")
	obj.SetNamespace("ns")
	obj.SetLabels(map[string]string{meta.InstanceKey: "tnt"})
	obj.SetGeneration(1)

	plat := sdktypes.PlatformSpec{
		Topology: sdktypes.TopologySpec{
			StorageShards:   1,
			StorageReplicas: 1,
			RouterEnabled:   true,
			RouterShards:    1,
			RouterReplicas:  1,
		},
		RouterEnabled: true,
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
	return &cluster.Handle{
		Object:  obj,
		Plat:    plat,
		Config:  cfg,
		Hooks:   plainTNTHooks{bootstrap: true},
		Labels:  meta.DefaultLabelScheme(),
		Mutator: sdktypes.NopMutator{},
	}
}

type tarantoolParityHooks struct {
	bootstrap bool
}

func (tarantoolParityHooks) RolesCfg() map[string]any              { return sdkconfig.MetricsExportRolesCfg() }
func (tarantoolParityHooks) ExtraUsers() []sdktypes.CredentialUser { return nil }
func (tarantoolParityHooks) ShardingRoles(group string) []string {
	switch group {
	case sdktypes.GroupRouters:
		return []string{"router"}
	case sdktypes.GroupStorages:
		return []string{"storage"}
	default:
		return nil
	}
}
func (h tarantoolParityHooks) BootstrapEnabled() bool              { return h.bootstrap }
func (tarantoolParityHooks) ProductConfigDefaults() map[string]any { return nil }
func (tarantoolParityHooks) ConfigFingerprintExtra() string        { return "tdb-parity" }

func tdbFixtureHandle() *cluster.Handle {
	obj := &unstructured.Unstructured{}
	obj.SetGroupVersionKind(corev1.SchemeGroupVersion.WithKind("ConfigMap"))
	obj.SetName("tdb")
	obj.SetNamespace("ns")
	obj.SetLabels(map[string]string{meta.InstanceKey: "tdb"})
	obj.SetGeneration(1)

	plat := sdktypes.PlatformSpec{
		Topology: sdktypes.TopologySpec{
			StorageShards:   1,
			StorageReplicas: 1,
			RouterEnabled:   true,
			RouterShards:    1,
			RouterReplicas:  1,
		},
		RouterEnabled: true,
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
	hooks := tarantoolParityHooks{bootstrap: true}
	return &cluster.Handle{
		Object:  obj,
		Plat:    plat,
		Config:  cfg,
		Hooks:   hooks,
		Labels:  meta.DefaultLabelScheme(),
		Mutator: sdktypes.NopMutator{},
	}
}

var _ sdktypes.ProductHooks = tarantoolParityHooks{}

func yamlToMap(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := yaml.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("unmarshal yaml: %v", err)
	}
	return m
}

func instanceSubtree(t *testing.T, yamlDoc string, path ...string) map[string]any {
	t.Helper()
	cur := any(yamlToMap(t, yamlDoc))
	for _, p := range path {
		m, ok := cur.(map[string]any)
		if !ok {
			t.Fatalf("path %q: not a map", p)
		}
		cur = m[p]
	}
	out, ok := cur.(map[string]any)
	if !ok {
		t.Fatalf("instance at %v is not a map: %T", path, cur)
	}
	return out
}

func normalizeYAML(v any) any {
	switch x := v.(type) {
	case map[string]any:
		if len(x) == 0 {
			return map[string]any{}
		}
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = normalizeYAML(val)
		}
		return out
	case map[interface{}]interface{}:
		out := make(map[string]any, len(x))
		for k, val := range x {
			ks, ok := k.(string)
			if !ok {
				continue
			}
			out[ks] = normalizeYAML(val)
		}
		return out
	case []interface{}:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = normalizeYAML(val)
		}
		return out
	default:
		return x
	}
}

var _ sdktypes.ProductHooks = plainTNTHooks{}
