package config

import (
	"context"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/runtime"

	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
)

func TestValidateProductNativeConfig_InvalidType(t *testing.T) {
	native := &commonv1.NativeConfig{RawExtension: runtime.RawExtension{
		Raw: []byte(`{"global":{"log":{"level":42}}}`),
	}}
	err := ValidateProductNativeConfig(context.Background(), native, "3.3.3")
	if err == nil {
		t.Fatal("expected schema validation error")
	}
	if !IsInvalidConfig(err) {
		t.Fatalf("expected InvalidConfig, got %T: %v", err, err)
	}
}

func TestWrapValidationError_KeyPath(t *testing.T) {
	h := fixtureHandle("demo", true, 1, 1, 1, 1)
	h.Config.Hierarchy.Global = map[string]any{
		"log": map[string]any{"level": 42},
	}
	err := ValidateGoconfYAML(context.Background(), h, testHooks{bootstrap: true})
	if err == nil {
		t.Fatal("expected validation error")
	}
	wrapped := WrapValidationError(err)
	if !IsInvalidConfig(wrapped) {
		t.Fatalf("expected InvalidConfigError, got %T", wrapped)
	}
	if wrapped.Error() == "" || !strings.Contains(wrapped.Error(), "invalid config") {
		t.Fatalf("expected invalid config message: %q", wrapped.Error())
	}
}
