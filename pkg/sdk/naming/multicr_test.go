package naming

import (
	"fmt"
	"testing"
)

func TestReplicasetName(t *testing.T) {
	t.Parallel()
	if got := ReplicasetName("storages", 1); got != "storages-001" {
		t.Fatalf("got %q", got)
	}
	if got := ReplicasetName("routers", 12); got != "routers-012" {
		t.Fatalf("got %q", got)
	}
	if got := ReplicasetName("g", 0); got != "g-000" {
		t.Fatalf("zero index: %q", got)
	}
	if got := ReplicasetName("g", 999); got != "g-999" {
		t.Fatalf("max index: %q", got)
	}
}

func TestInstanceName(t *testing.T) {
	t.Parallel()
	if got := InstanceName("storages-001", 0); got != "storages-001-0" {
		t.Fatalf("got %q", got)
	}
	if got := InstanceName("routers-012", 3); got != "routers-012-3" {
		t.Fatalf("got %q", got)
	}
}

func FuzzReplicasetName(f *testing.F) {
	f.Add("storages", 1)
	f.Add("", 0)
	f.Fuzz(func(t *testing.T, group string, index int) {
		if index < 0 {
			index = -index
		}
		index %= 1000
		got := ReplicasetName(group, index)
		want := fmt.Sprintf("%s-%03d", group, index)
		if got != want {
			t.Fatalf("got %q want %q", got, want)
		}
	})
}

func TestRouterHost(t *testing.T) {
	t.Parallel()
	if got, want := RouterHost("ns"), "routers-001-0.routers-001.ns.svc.cluster.local"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestStoragePod(t *testing.T) {
	t.Parallel()
	pod, svc := StoragePod(1, 2)
	if pod != "storages-002-2" || svc != "storages-002" {
		t.Fatalf("got %q %q", pod, svc)
	}
}
