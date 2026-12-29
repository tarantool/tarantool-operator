package config

import (
	"testing"

	"github.com/tarantool/go-config/v2/tarantool"
)

func TestSchemaVersionForImageTag(t *testing.T) {
	versions := tarantool.SchemaVersions()
	if len(versions) == 0 {
		t.Fatal("no embedded schemas")
	}
	latest := versions[len(versions)-1]

	if got := SchemaVersionForImageTag(""); got != latest {
		t.Fatalf("empty: got %q want %q", got, latest)
	}
	if got := SchemaVersionForImageTag("latest"); got != latest {
		t.Fatalf("latest: got %q want %q", got, latest)
	}
	if got := SchemaVersionForImageTag("3.3.3"); got != "3.3.3" {
		t.Fatalf("exact: got %q", got)
	}
	if got := SchemaVersionForImageTag("3.3.3-enterprise"); got != "3.3.3" {
		t.Fatalf("suffix: got %q", got)
	}
	if got := SchemaVersionForImageTag("registry/tarantool:3.1.0"); got != "3.1.0" {
		t.Fatalf("repo:tag: got %q", got)
	}
	if got := SchemaVersionForImageTag("3.0.5"); got != "3.0.2" {
		t.Fatalf("fallback lte: got %q", got)
	}
}

func TestNormalizeImageTag(t *testing.T) {
	if got := normalizeImageTag("  "); got != "" {
		t.Fatalf("whitespace: %q", got)
	}
	if got := normalizeImageTag("my.registry/app:3.4.1"); got != "3.4.1" {
		t.Fatalf("full ref: %q", got)
	}
}
