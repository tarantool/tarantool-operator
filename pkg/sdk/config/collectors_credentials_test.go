package config

import (
	"context"
	"strings"
	"testing"

	sdkgoconf "tarantool-operator/pkg/sdk/config/goconf"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

func TestCollectConfigContext_envBindings(t *testing.T) {
	h := fixtureHandle("demo", false, 1, 1, 0, 0)
	h.Plat.Credentials.ExtraUsers = []sdktypes.CredentialUser{{
		Name:               "reader",
		PasswordSecretName: "reader-secret",
		Roles:              []string{"read"},
	}}
	ctx := CollectConfigContext(h)
	cfg, _ := ctx["config"].(map[string]any)
	contextMap, _ := cfg["context"].(map[string]any)
	if len(contextMap) != 3 {
		t.Fatalf("context keys: %+v", contextMap)
	}
	for key, raw := range contextMap {
		m, ok := raw.(map[string]any)
		if !ok || m["from"] != "env" {
			t.Fatalf("context.%s: %+v", key, raw)
		}
	}
}

func TestCollectCredentials_placeholdersOnly(t *testing.T) {
	h := fixtureHandle("demo", false, 1, 1, 0, 0)
	h.Plat.Credentials.ExtraUsers = []sdktypes.CredentialUser{{
		Name:               "reader",
		PasswordSecretName: "reader-secret",
		Roles:              []string{"read"},
	}}
	creds := CollectCredentials(h)
	users, _ := creds["credentials"].(map[string]any)
	usersMap, _ := users["users"].(map[string]any)
	for user, raw := range usersMap {
		um, _ := raw.(map[string]any)
		pw, _ := um["password"].(string)
		if !isContextPasswordPlaceholder(pw) {
			t.Fatalf("user %q password %q is not a context placeholder", user, pw)
		}
	}
}

func TestCollectCredentials_matchesCredentialEnv(t *testing.T) {
	h := fixtureHandle("demo", false, 1, 1, 0, 0)
	h.Plat.Credentials.ExtraUsers = []sdktypes.CredentialUser{{
		Name:               "reader",
		PasswordSecretName: "reader-secret",
		Roles:              []string{"read"},
	}}
	ctx := CollectConfigContext(h)
	creds := CollectCredentials(h)
	cfg, _ := ctx["config"].(map[string]any)
	contextMap, _ := cfg["context"].(map[string]any)
	users, _ := creds["credentials"].(map[string]any)
	usersMap, _ := users["users"].(map[string]any)

	reader, _ := usersMap["reader"].(map[string]any)
	pw, _ := reader["password"].(string)
	if !strings.Contains(pw, "extra_user_reader_password") {
		t.Fatalf("reader placeholder: %q", pw)
	}
	readerCtx, _ := contextMap["extra_user_reader_password"].(map[string]any)
	env, _ := readerCtx["env"].(string)
	if env != extraUserCredEnv("reader") {
		t.Fatalf("context env %q want %q", env, extraUserCredEnv("reader"))
	}
	for _, e := range CredentialEnv(h) {
		if e.Name == env && e.ValueFrom == nil {
			t.Fatalf("missing secret ref for %q", env)
		}
	}
}

func TestValidateCredentialCollectors_rejectsLiteralPassword(t *testing.T) {
	src := []sdkgoconf.NamedMap{{
		Name: "credentials",
		Data: map[string]any{
			"credentials": map[string]any{
				"users": map[string]any{
					"evil": map[string]any{"password": "plaintext"},
				},
			},
		},
	}}
	err := ValidateCredentialCollectors(src)
	if err == nil || !IsInvalidConfig(err) {
		t.Fatalf("expected InvalidConfig, got %v", err)
	}
}

func TestValidateGoconfYAML_credentialsSafe(t *testing.T) {
	h := fixtureHandle("demo", true, 1, 1, 1, 1)
	if err := ValidateGoconfYAML(context.Background(), h, testHooks{bootstrap: true}); err != nil {
		t.Fatalf("validate: %v", err)
	}
}

func TestCollectReplicationSettings_failover(t *testing.T) {
	h := fixtureHandle("demo", false, 1, 1, 0, 0)
	h.Config.Failover = sdktypes.FailoverManual
	rep := CollectReplicationSettings(h)
	replication, _ := rep["replication"].(map[string]any)
	if replication["failover"] != failoverManual {
		t.Fatalf("failover: %+v", replication)
	}
}
