package config

import (
	"testing"
)

func TestApplyShardingMap(t *testing.T) {
	t.Parallel()
	g := map[string]any{"roles": []string{"roles.crud-router"}}
	applyShardingMap(g, nil)
	if g["sharding"] != nil {
		t.Fatal("cleared sharding")
	}
	applyShardingMap(g, []string{"router"})
	sh, _ := g["sharding"].(map[string]any)
	roles, _ := sh["roles"].([]any)
	if sh == nil || len(roles) != 1 || roles[0] != "router" {
		t.Fatal(g["sharding"])
	}
}

func TestMetricsExportRolesCfg(t *testing.T) {
	t.Parallel()
	cfg := MetricsExportRolesCfg()
	if cfg["roles.metrics-export"] == nil {
		t.Fatal(cfg)
	}
}

func TestBuildDocumentMap_UsesHooksSharding(t *testing.T) {
	t.Parallel()
	h := fixtureHandle("demo", true, 1, 1, 1, 1)
	doc, err := buildDocumentMap(h, testHooks{})
	if err != nil {
		t.Fatal(err)
	}
	groups, ok := doc["groups"].(map[string]any)
	if !ok {
		t.Fatal("groups")
	}
	routers, ok := groups["routers"].(map[string]any)
	if !ok {
		t.Fatal("routers")
	}
	sh, ok := routers["sharding"].(map[string]any)
	if !ok {
		t.Fatal("sharding")
	}
	shRoles, ok := sh["roles"].([]any)
	if !ok || shRoles[0] != "router" {
		t.Fatal(routers["sharding"])
	}
	storages, ok := groups["storages"].(map[string]any)
	if !ok {
		t.Fatal("storages")
	}
	stSh, ok := storages["sharding"].(map[string]any)
	if !ok {
		t.Fatal("storage sharding")
	}
	stRoles, ok := stSh["roles"].([]any)
	if !ok || stRoles[0] != "storage" {
		t.Fatal(storages["sharding"])
	}
}
