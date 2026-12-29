package goconf_test

import (
	"context"
	"testing"

	ttcluster "github.com/tarantool/tt/lib/cluster"
	"gopkg.in/yaml.v3"

	sdkconfig "tarantool-operator/pkg/sdk/config"
)

func TestParity_TTClusterValidate_GoldenPlainTNT(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := tntFixtureHandle()
	hooks := plainTNTHooks{bootstrap: true}

	yamlDoc, err := sdkconfig.MarshalGoconfYAML(ctx, h, hooks)
	if err != nil {
		t.Fatalf("MarshalGoconfYAML: %v", err)
	}
	validateTTClusterYAML(t, yamlDoc)
}

func TestParity_TTClusterValidate_GoldenTDB(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := tdbFixtureHandle()
	yamlDoc, err := sdkconfig.MarshalGoconfYAML(ctx, h, h.Hooks)
	if err != nil {
		t.Fatalf("MarshalGoconfYAML: %v", err)
	}
	validateTTClusterYAML(t, yamlDoc)
}

func validateTTClusterYAML(t *testing.T, yamlDoc string) {
	t.Helper()
	cfg := ttcluster.NewConfig()
	if err := yaml.Unmarshal([]byte(yamlDoc), cfg); err != nil {
		t.Fatalf("unmarshal tt cluster config: %v", err)
	}
	if err := ttcluster.Validate(cfg, ttcluster.TarantoolSchema); err != nil {
		t.Fatalf("tt/lib/cluster Validate: %v", err)
	}
}
