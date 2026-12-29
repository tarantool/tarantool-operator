package goconf

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	goconf "github.com/tarantool/go-config/v2"
	"github.com/tarantool/go-config/v2/collectors"
	"github.com/tarantool/go-config/v2/tarantool"
)

// NamedMap is a labeled document fragment for go-config collectors.
type NamedMap struct {
	Name string
	Data map[string]any
}

// BuildFromMaps assembles go-config from ordered collector maps (low → high priority).
func BuildFromMaps(ctx context.Context, sources []NamedMap, validate bool) (goconf.Config, error) {
	schemaVersion := ""
	if validate {
		schemaVersion = latestTarantoolSchemaVersion()
	}
	return buildFromMaps(ctx, sources, schemaVersion, validate)
}

func buildFromMaps(ctx context.Context, sources []NamedMap, schemaVersion string, validate bool) (goconf.Config, error) {
	b := goconf.NewBuilder()
	for _, src := range sources {
		if len(src.Data) == 0 {
			continue
		}
		b = b.AddCollector(collectors.NewMap(src.Data).WithName(src.Name))
	}
	b = b.WithInheritance(goconf.Levels(goconf.Global, "groups", "replicasets", "instances"))
	if validate {
		schema, err := tarantool.Schema(schemaVersion)
		if err != nil {
			return goconf.Config{}, fmt.Errorf("tarantool schema %q: %w", schemaVersion, err)
		}
		var errSchema error
		b, errSchema = b.WithJSONSchema(bytes.NewReader(schema))
		if errSchema != nil {
			return goconf.Config{}, fmt.Errorf("json schema: %w", errSchema)
		}
	} else {
		b = b.WithoutValidation()
	}
	cfg, errs := b.Build(ctx)
	if len(errs) > 0 {
		return goconf.Config{}, errors.Join(errs...)
	}
	return cfg, nil
}

// MarshalYAMLFromMaps renders config.yml via go-config.
func MarshalYAMLFromMaps(ctx context.Context, sources []NamedMap, validate bool) (string, error) {
	cfg, err := BuildFromMaps(ctx, sources, validate)
	if err != nil {
		return "", err
	}
	raw, err := cfg.MarshalYAML()
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// ValidateFromMaps checks assembled config against Tarantool JSON Schema.
func ValidateFromMaps(ctx context.Context, sources []NamedMap) error {
	return ValidateFromMapsVersion(ctx, sources, latestTarantoolSchemaVersion())
}

// ValidateFromMapsVersion checks assembled config against a specific schema version.
func ValidateFromMapsVersion(ctx context.Context, sources []NamedMap, schemaVersion string) error {
	cfg, err := buildFromMaps(ctx, sources, schemaVersion, true)
	if err != nil {
		return err
	}
	if errs := cfg.Validate(); len(errs) > 0 {
		return errors.Join(errs...)
	}
	return nil
}

func latestTarantoolSchemaVersion() string {
	versions := tarantool.SchemaVersions()
	if len(versions) == 0 {
		return ""
	}
	return versions[len(versions)-1]
}
