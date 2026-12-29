package config_test

import (
	"strings"
	"testing"

	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
	"tarantool-operator/pkg/sdk/config"
)

func TestValidateConfigDelivery(t *testing.T) {
	t.Parallel()
	for _, typ := range []string{"", config.PublishModeFile, " file "} {
		if err := config.ValidateConfigDelivery(commonv1.ConfigDeliverySpec{Type: typ}); err != nil {
			t.Fatalf("type %q: %v", typ, err)
		}
	}
	for _, typ := range []string{"etcd", "tarantool"} {
		err := config.ValidateConfigDelivery(commonv1.ConfigDeliverySpec{Type: typ})
		if err == nil || !strings.Contains(err.Error(), "requires Tarantool Enterprise Edition") {
			t.Fatalf("type %q: want EE message, got %v", typ, err)
		}
	}
	err := config.ValidateConfigDelivery(commonv1.ConfigDeliverySpec{Type: "bogus"})
	if err == nil || !strings.Contains(err.Error(), `"bogus" is not supported`) || strings.Contains(err.Error(), "Enterprise") {
		t.Fatalf("bogus: want not-supported message, got %v", err)
	}
}
