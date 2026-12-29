package config

import (
	"context"
	"testing"

	sdkgoconf "tarantool-operator/pkg/sdk/config/goconf"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

type tarantoolLikeHooks struct {
	testHooks
}

func (tarantoolLikeHooks) RolesCfg() map[string]any { return MetricsExportRolesCfg() }

func (tarantoolLikeHooks) ShardingRoles(group string) []string {
	switch group {
	case sdktypes.GroupRouters:
		return []string{"router"}
	case sdktypes.GroupStorages:
		return []string{"storage"}
	default:
		return nil
	}
}

type appRolesHooks struct {
	testHooks
}

func (appRolesHooks) RolesCfg() map[string]any {
	out := MetricsExportRolesCfg()
	out["roles.app-storage"] = map[string]any{
		"queues": []map[string]any{{"name": "orders", "deduplication_mode": "keep_latest"}},
	}
	return out
}

func (appRolesHooks) ProductConfigDefaults() map[string]any {
	return map[string]any{
		"credentials": map[string]any{
			"roles": map[string]any{
				"app_producer": map[string]any{},
				"app_consumer": map[string]any{},
			},
		},
	}
}

type storageOnlyHooks struct {
	testHooks
}

func (storageOnlyHooks) RolesCfg() map[string]any {
	out := MetricsExportRolesCfg()
	out["app/aggregator_role"] = map[string]any{
		"default_column_values_limit": 20000,
		"schema": map[string]any{
			"datafusion": map[string]any{"public": map[string]any{}},
		},
	}
	return out
}

func (storageOnlyHooks) ShardingRoles(string) []string { return nil }

func (storageOnlyHooks) ProductConfigDefaults() map[string]any { return nil }

type augmentExternalGroup struct{}

func (augmentExternalGroup) AugmentConfig(doc map[string]any) error {
	groups, _ := doc["groups"].(map[string]any)
	if groups == nil {
		groups = map[string]any{}
		doc["groups"] = groups
	}
	groups["external"] = map[string]any{
		"replicasets": map[string]any{
			"replicaset-external-0": map[string]any{
				"instances": map[string]any{
					"peer-0": InstanceDocMap("peer.example:3301", false),
				},
			},
		},
	}
	return nil
}

func (augmentExternalGroup) FingerprintExtra() string { return "ext" }

func TestCollectProductDefaults_appRolesAndStorageOnly(t *testing.T) {
	if got := CollectProductDefaults(appRolesHooks{}); got["credentials"] == nil {
		t.Fatal("app credentials roles")
	}
	if got := CollectProductDefaults(storageOnlyHooks{}); len(got) != 0 {
		t.Fatalf("storage-only defaults in chart: %+v", got)
	}
}

func TestCollectTopology_productRolesCfg(t *testing.T) {
	h := fixtureHandle("demo", true, 1, 1, 1, 1)

	tdb := CollectTopology(h, tarantoolLikeHooks{})
	groups, _ := tdb["groups"].(map[string]any)
	routers, _ := groups["routers"].(map[string]any)
	if routers["roles_cfg"] == nil || routers["sharding"] == nil {
		t.Fatalf("tdb topology: %+v", routers)
	}

	appH := CollectTopology(h, appRolesHooks{})
	appGroups, _ := appH["groups"].(map[string]any)
	storages, _ := appGroups["storages"].(map[string]any)
	cfg, _ := storages["roles_cfg"].(map[string]any)
	if cfg["roles.app-storage"] == nil {
		t.Fatalf("app roles_cfg: %+v", cfg)
	}

	soH := CollectTopology(h, storageOnlyHooks{})
	soGroups, _ := soH["groups"].(map[string]any)
	soStorages, _ := soGroups["storages"].(map[string]any)
	if soStorages["sharding"] != nil {
		t.Fatalf("storage-only sharding must be absent in topology collector: %+v", soStorages["sharding"])
	}
	soCfg, _ := soStorages["roles_cfg"].(map[string]any)
	if soCfg["app/aggregator_role"] == nil {
		t.Fatal("storage-only aggregator schema missing")
	}
}

func TestCollectProductAugment_externalGroup(t *testing.T) {
	h := fixtureHandle("demo", false, 1, 1, 0, 0)
	h.Augmenter = augmentExternalGroup{}
	aug, err := CollectProductAugment(h, tarantoolLikeHooks{})
	if err != nil {
		t.Fatal(err)
	}
	groups, _ := aug["groups"].(map[string]any)
	if groups["external"] == nil {
		t.Fatalf("augment: %+v", aug)
	}
}

func TestConfigCollectors_productLayers(t *testing.T) {
	h := fixtureHandle("demo", true, 1, 1, 1, 1)
	h.Augmenter = augmentExternalGroup{}
	src, err := configCollectors(h, appRolesHooks{})
	if err != nil {
		t.Fatal(err)
	}
	var hasDefaults, hasAugment bool
	for _, s := range src {
		switch s.Name {
		case "product-defaults":
			hasDefaults = true
			if s.Data["credentials"] == nil {
				t.Fatal("product-defaults")
			}
		case "product-augment":
			hasAugment = true
		}
	}
	if !hasDefaults || !hasAugment {
		t.Fatalf("collectors: defaults=%v augment=%v", hasDefaults, hasAugment)
	}
	if err := ValidateGoconfYAML(context.Background(), h, appRolesHooks{}); err != nil {
		t.Fatalf("validate: %v", err)
	}
}

func TestBuildDocumentMap_matchesCollectorMerge(t *testing.T) {
	h := fixtureHandle("demo", true, 1, 1, 1, 1)
	h.Augmenter = augmentExternalGroup{}
	hooks := tarantoolLikeHooks{}
	doc, err := buildDocumentMap(h, hooks)
	if err != nil {
		t.Fatal(err)
	}
	yaml, err := MarshalGoconfYAML(context.Background(), h, hooks)
	if err != nil {
		t.Fatal(err)
	}
	_ = yaml
	if doc["groups"] == nil {
		t.Fatal("groups missing")
	}
	groups, _ := doc["groups"].(map[string]any)
	if groups["external"] == nil {
		t.Fatal("extrepl group missing from buildDocumentMap")
	}
}

func TestMergeCollectorSources_productDefaults(t *testing.T) {
	src := []sdkgoconf.NamedMap{
		{Name: "topology", Data: CollectTopology(fixtureHandle("x", true, 1, 1, 1, 1), appRolesHooks{})},
		{Name: "product-defaults", Data: CollectProductDefaults(appRolesHooks{})},
	}
	merged := mergeCollectorSources(src)
	if merged["credentials"] == nil {
		t.Fatal(merged)
	}
	st, _ := merged["groups"].(map[string]any)
	if st["storages"] == nil {
		t.Fatal("topology preserved")
	}
}

func TestBuildDocumentMap_appGroupRolesFromHierarchy(t *testing.T) {
	h := fixtureHandle("demo", true, 1, 1, 1, 1)
	h.Config.Hierarchy.Groups = map[string]any{
		"routers": map[string]any{
			"roles": []any{"roles.app-router", "roles.metrics-export"},
		},
		"storages": map[string]any{
			"roles": []any{"roles.app-storage", "roles.metrics-export"},
		},
	}
	src, err := configCollectors(h, appRolesHooks{})
	if err != nil {
		t.Fatal(err)
	}
	doc := mergeCollectorSources(src)
	groups, _ := doc["groups"].(map[string]any)
	routers, _ := groups["routers"].(map[string]any)
	roles, _ := routers["roles"].([]any)
	if len(roles) != 2 || roles[0] != "roles.app-router" {
		t.Fatalf("routers roles: %+v", routers["roles"])
	}
	storages, _ := groups["storages"].(map[string]any)
	stRoles, _ := storages["roles"].([]any)
	if len(stRoles) != 2 || stRoles[0] != "roles.app-storage" {
		t.Fatalf("storages roles: %+v", storages["roles"])
	}
	cfg, _ := storages["roles_cfg"].(map[string]any)
	if cfg["roles.app-storage"] == nil || cfg["roles.metrics-export"] == nil {
		t.Fatalf("roles_cfg: %+v", cfg)
	}
}
