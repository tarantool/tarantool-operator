package config

import (
	"testing"

	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
)

func TestPublishTarget_file(t *testing.T) {
	cs := commonv1.ConfigStorageSpec{File: &commonv1.FileConfigStorageSpec{}}
	out := PublishTargetFromConfigStorage("demo", "", cs)
	if out.Mode != PublishModeFile || out.FileSecretName != "demo-config" {
		t.Fatalf("%+v", out)
	}
}

func TestPublishTarget_defaultsToFile(t *testing.T) {
	out := PublishTargetFromConfigStorage("demo", "", commonv1.ConfigStorageSpec{})
	if out.Mode != PublishModeFile {
		t.Fatalf("%+v", out)
	}
}
