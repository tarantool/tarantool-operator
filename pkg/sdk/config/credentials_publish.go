package config

import (
	"errors"
	"fmt"
	"strings"

	sdkgoconf "tarantool-operator/pkg/sdk/config/goconf"
)

// ErrLiteralCredentialPassword reports a non-placeholder password in published config.
var ErrLiteralCredentialPassword = errors.New("literal credential password in published config")

// ValidateCredentialCollectors checks operator-owned context/credentials fragments.
func ValidateCredentialCollectors(sources []sdkgoconf.NamedMap) error {
	for _, src := range sources {
		switch src.Name {
		case collectorConfigContext:
			if err := validateConfigContextFragment(src.Data); err != nil {
				return err
			}
		case yamlKeyCredentials:
			if err := validateCredentialsFragment(src.Data); err != nil {
				return err
			}
		}
	}
	merged := mergeCollectorSources(sources)
	return validatePublishedCredentialSafety(merged)
}

func mergeCollectorSources(sources []sdkgoconf.NamedMap) map[string]any {
	var doc map[string]any
	for _, src := range sources {
		if len(src.Data) == 0 {
			continue
		}
		doc = deepMergeMaps(doc, src.Data)
	}
	return doc
}

func validateConfigContextFragment(data map[string]any) error {
	cfg, _ := data[yamlKeyConfig].(map[string]any)
	ctx, _ := cfg[yamlKeyContext].(map[string]any)
	for key, raw := range ctx {
		m, ok := raw.(map[string]any)
		if !ok {
			return credentialConfigError("config.context."+key, "must be an env binding")
		}
		if m["from"] != "env" {
			return credentialConfigError("config.context."+key, "must use {from: env, env: ...}")
		}
		env, _ := m["env"].(string)
		if strings.TrimSpace(env) == "" {
			return credentialConfigError("config.context."+key, "env name is required")
		}
	}
	return nil
}

func validateCredentialsFragment(data map[string]any) error {
	creds, _ := data["credentials"].(map[string]any)
	users, _ := creds["users"].(map[string]any)
	for user, raw := range users {
		um, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		pw, ok := um["password"].(string)
		if !ok || pw == "" {
			continue
		}
		if !isContextPasswordPlaceholder(pw) {
			return credentialConfigError("credentials.users."+user+".password",
				"must use config.context placeholder, not a literal secret")
		}
	}
	return nil
}

func validatePublishedCredentialSafety(doc map[string]any) error {
	creds, _ := doc["credentials"].(map[string]any)
	users, _ := creds["users"].(map[string]any)
	for user, raw := range users {
		um, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		pw, ok := um["password"].(string)
		if !ok || pw == "" {
			continue
		}
		if !isContextPasswordPlaceholder(pw) {
			return &InvalidConfigError{
				KeyPath: "credentials.users." + user + ".password",
				Cause:   fmt.Errorf("%w: use {{ context.* }} placeholder", ErrLiteralCredentialPassword),
			}
		}
	}
	return nil
}

func isContextPasswordPlaceholder(s string) bool {
	s = strings.TrimSpace(s)
	return strings.HasPrefix(s, "{{ context.") && strings.HasSuffix(s, " }}")
}

func credentialConfigError(keyPath, msg string) error {
	return &InvalidConfigError{
		KeyPath: keyPath,
		Cause:   errors.New(msg),
	}
}
