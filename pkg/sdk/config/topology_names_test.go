package config

import (
	"reflect"
	"testing"

	"k8s.io/apimachinery/pkg/runtime"
)

func rawYAML(s string) *runtime.RawExtension { return &runtime.RawExtension{Raw: []byte(s)} }

// The operator names replicasets routers-001 and pods routers-001-0. A config
// that declares other names would start pods whose --name is not in the
// config, so declared names are mapped onto the operator names by position.
func TestParseConfigHierarchy_MapsDeclaredTopologyToOperatorNames(t *testing.T) {
	t.Parallel()
	h, err := ParseConfigHierarchy(nil, rawYAML(`
storages:
  replicasets:
    replicaset-storage-10:
      instances: {s10a: {}}
    replicaset-storage-2:
      leader: s2b
      instances:
        s2a: {}
        s2b:
          iproto: {listen: [{uri: custom:3301}]}
routers:
  replicasets:
    r0:
      instances: {r0a: {}}
external:
  replicasets:
    peer:
      instances: {peer-0: {}}
`), nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	st := mapAt(t, mapAt(t, h.Groups, "storages"), "replicasets")
	if got := keysOf(st); !reflect.DeepEqual(got, []string{"replicaset-storage-0", "replicaset-storage-1"}) {
		t.Fatalf("storage replicasets = %v", got)
	}
	// Natural order: 2 sorts before 10.
	first := mapAt(t, st, "replicaset-storage-0")
	insts := mapAt(t, first, "instances")
	if got := keysOf(insts); !reflect.DeepEqual(got, []string{"storages-001-0", "storages-001-1"}) {
		t.Fatalf("first replicaset instances = %v", got)
	}
	if first["leader"] != "storages-001-1" {
		t.Fatalf("leader not remapped: %v", first["leader"])
	}
	if mapAt(t, insts, "storages-001-1")["iproto"] == nil {
		t.Fatal("per-instance settings were lost")
	}
	second := mapAt(t, mapAt(t, st, "replicaset-storage-1"), "instances")
	if got := keysOf(second); !reflect.DeepEqual(got, []string{"storages-002-0"}) {
		t.Fatalf("second replicaset instances = %v", got)
	}
	rt := mapAt(t, mapAt(t, h.Groups, "routers"), "replicasets")
	if got := keysOf(mapAt(t, mapAt(t, rt, "replicaset-router-0"), "instances")); !reflect.DeepEqual(got, []string{"routers-001-0"}) {
		t.Fatalf("router instances = %v", got)
	}
	ext := mapAt(t, mapAt(t, h.Groups, "external"), "replicasets")
	if _, ok := ext["peer"]; !ok {
		t.Fatalf("a group the operator does not own must keep its names, got %v", keysOf(ext))
	}
}

func keysOf(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sortNatural(out)
	return out
}

// mapAt returns m[key] as a map, failing the test when it is not one.
func mapAt(t *testing.T, m map[string]any, key string) map[string]any {
	t.Helper()
	out, ok := m[key].(map[string]any)
	if !ok {
		t.Fatalf("%q is not a map: %v", key, m[key])
	}
	return out
}
