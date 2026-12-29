package config

import (
	"context"
	"strings"
	"testing"

	"tarantool-operator/pkg/sdk/platform"
)

// replication.autoexpel is a record (enabled, by, prefix) in Tarantool 3.
// Once the vshard bootstrap is done the operator turns it on for storages, and
// the rendered config must still pass the schema, or every reconcile fails.
func TestAutoExpel_RendersAsASchemaValidRecordAfterBootstrap(t *testing.T) {
	h := fixtureHandle("demo", true, 1, 1, 1, 1)
	h.Object.SetAnnotations(map[string]string{platform.AnnBootstrapDone: "fp"})

	if err := ValidateConfigYAML(context.Background(), h); err != nil {
		t.Fatalf("config after bootstrap fails the Tarantool schema: %v", err)
	}
	out := renderConfigYAML(h)
	for _, want := range []string{"autoexpel:", "enabled: true", "by: prefix", "prefix: storages-"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
}

func TestAutoExpel_OffBeforeBootstrap(t *testing.T) {
	h := fixtureHandle("demo", true, 1, 1, 1, 1)
	if out := renderConfigYAML(h); strings.Contains(out, "autoexpel") {
		t.Fatalf("autoexpel must wait for the bootstrap:\n%s", out)
	}
}

// With iproto TLS the instances also dial each other: replication through
// iproto.advertise.peer and vshard through iproto.advertise.sharding. A
// listener that only speaks TLS and a client that dials in plain text never
// connect, so both advertise blocks carry the transport and the CA. Tarantool
// refuses params without an uri at start, which the JSON schema does not catch,
// so the uri must sit next to them.
func TestTLS_InstancesDialEachOtherOverTLS(t *testing.T) {
	t.Parallel()
	h := fixtureHandle("demo", true, 1, 1, 1, 1)
	h.Plat.TLS.Enabled = true
	if err := ValidateConfigYAML(context.Background(), h); err != nil {
		t.Fatalf("config with TLS fails the schema: %v", err)
	}
	adv := mapAt(t, mapAt(t, InstanceDocMap("host:3301", true), "iproto"), "advertise")
	for _, who := range []string{"peer", "sharding"} {
		block := mapAt(t, adv, who)
		if block["uri"] != "host:3301" {
			t.Fatalf("advertise.%s.uri = %v, params need an uri", who, block["uri"])
		}
		params := mapAt(t, block, "params")
		if params["transport"] != "ssl" || params["ssl_ca_file"] != tlsCAPath {
			t.Fatalf("advertise.%s.params = %v, want transport ssl and the CA at %s", who, params, tlsCAPath)
		}
	}
}

func TestTLS_NoDialParamsWithoutTLS(t *testing.T) {
	t.Parallel()
	adv := mapAt(t, mapAt(t, InstanceDocMap("host:3301", false), "iproto"), "advertise")
	for _, who := range []string{"peer", "sharding"} {
		if _, ok := adv[who]; ok {
			t.Fatalf("advertise.%s set without TLS", who)
		}
	}
}
