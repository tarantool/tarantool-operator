package config

import "testing"

func TestBuildDocument_topologyFromPlatformSpec(t *testing.T) {
	h := fixtureHandle("app", true, 2, 2, 1, 1)
	doc, err := buildDocumentMap(h, h.Hooks)
	if err != nil {
		t.Fatal(err)
	}
	groups, ok := doc["groups"].(map[string]any)
	if !ok {
		t.Fatal("groups missing")
	}
	storagesMap, ok := groups["storages"].(map[string]any)
	if !ok {
		t.Fatal("storages missing")
	}
	replicasets, ok := storagesMap["replicasets"].(map[string]any)
	if !ok {
		t.Fatal("replicasets missing")
	}
	rsMap, ok := replicasets["replicaset-storage-0"].(map[string]any)
	if !ok {
		t.Fatal("replicaset-storage-0 missing")
	}
	rs, ok := rsMap["instances"].(map[string]any)
	if !ok {
		t.Fatal("instances missing")
	}
	if _, ok := rs["storages-001-0"]; !ok {
		t.Fatalf("missing instance storages-001-0: %#v", rs)
	}
}
