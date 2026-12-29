package config

import (
	"testing"

	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
)

func TestValidateImmutableConfigDelivery(t *testing.T) {
	t.Parallel()
	old := commonv1.ConfigDeliverySpec{Type: "file"}
	cur := commonv1.ConfigDeliverySpec{Type: "tarantool"}
	if err := ValidateImmutableConfigDelivery(old, old); err != nil {
		t.Fatalf("same mode: %v", err)
	}
	if err := ValidateImmutableConfigDelivery(old, cur); err == nil {
		t.Fatal("expected deny on delivery type change")
	}
}
