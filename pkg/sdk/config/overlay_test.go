package config

import (
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/runtime"
)

func TestParseConfigHierarchy_AllowTopologyInGroups(t *testing.T) {
	groups := &runtime.RawExtension{Raw: []byte(`{"storages":{"replicasets":{"replicaset-storage-0":{"instances":{"demo-storage-0-0":{}}}}}}`)}
	hier, err := ParseConfigHierarchy(nil, groups, nil, nil, nil)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if _, ok := TopologySpecFromHierarchy(hier); !ok {
		t.Fatal("expected topology from groups")
	}
}

func TestParseConfigHierarchy_DenyPassword(t *testing.T) {
	global := &runtime.RawExtension{Raw: []byte(`{"credentials":{"users":{"x":{"password":"no"}}}}`)}
	if _, err := ParseConfigHierarchy(global, nil, nil, nil, nil); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("err=%v", err)
	}
}

func TestParseConfigHierarchy_DenyForbiddenKeys(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		raw  string
		path string // config.global | config.groups | config.document
	}{
		{"credentials block", `{"credentials":{"users":{}}}`, "global"},
		{"config.context", `{"config":{"context":{"client_password":{"from":"env"}}}}`, "global"},
		{"secret token key", `{"audit_log":{"token":"x"}}`, "global"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ext := &runtime.RawExtension{Raw: []byte(tc.raw)}
			var err error
			switch tc.path {
			case "global":
				_, err = ParseConfigHierarchy(ext, nil, nil, nil, nil)
			case "groups":
				_, err = ParseConfigHierarchy(nil, ext, nil, nil, nil)
			case "document":
				_, err = ParseConfigHierarchy(nil, nil, nil, nil, ext)
			default:
				t.Fatalf("unknown path %q", tc.path)
			}
			if err == nil || !strings.Contains(err.Error(), "denied") {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestParseConfigHierarchy_AllowSafeOverlay(t *testing.T) {
	t.Parallel()
	global := &runtime.RawExtension{Raw: []byte(`{"log":{"level":"verbose"},"memtx":{"memory":536870912}}`)}
	if _, err := ParseConfigHierarchy(global, nil, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	groups := &runtime.RawExtension{Raw: []byte(`{"storages":{"memtx":{"memory":1073741824},"replicasets":{"replicaset-storage-0":{"instances":{"x-0":{}}}}}}`)}
	if _, err := ParseConfigHierarchy(nil, groups, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
}

func TestOverlayPathDenied(t *testing.T) {
	t.Parallel()
	allowed := []string{
		"config.global.log.level",
		"config.groups.storages.memtx.memory",
		"config.global.replication.failover",
		"config.groups.storages.replicasets",
		"config.groups.foo.replicasets",
		"config.groups.storages.replicasets.rs0.instances",
		"config.groups.storages.replicasets.rs0.leader",
		"config.global.iproto.listen",
		"config.global.replication.bootstrap_leader",
	}
	for _, p := range allowed {
		if overlayPathDenied(p) {
			t.Fatalf("%q should be allowed", p)
		}
	}
	denied := []string{
		"config.global.credentials.users",
		"config.global.config.context.client_password",
	}
	for _, p := range denied {
		if !overlayPathDenied(p) {
			t.Fatalf("%q should be denied", p)
		}
	}
}

func TestRenderConfigYAML_HierarchyGlobalMergesLog(t *testing.T) {
	h := fixtureHandle("demo", true, 1, 1, 1, 1)
	h.Config.Hierarchy.Global = map[string]any{
		"log": map[string]any{"level": "verbose"},
	}
	out := renderConfigYAML(h)
	if !strings.Contains(out, "level: verbose") {
		t.Fatalf("%s", out)
	}
}

func TestRenderConfigYAML_PlainTNTRolesViaConfigGroups(t *testing.T) {
	h := fixtureHandle("demo", true, 1, 1, 1, 1)
	h.Config.Hierarchy.Groups = map[string]any{
		"routers": map[string]any{
			"roles": []any{},
			"app":   map[string]any{"module": ""},
		},
		"storages": map[string]any{
			"roles": []any{},
		},
	}
	out := renderConfigYAML(h)
	if strings.Contains(out, "crud-router") || strings.Contains(out, "crud-storage") {
		t.Fatalf("plain TNT roles via config.groups:\n%s", out)
	}
}
