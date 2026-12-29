package meta

import (
	"testing"

	"tarantool-operator/pkg/sdk/platform"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

func TestBaseLabelsUsesPlatformRoleKey(t *testing.T) {
	got := BaseLabels(sdktypes.LabelScheme{
		AppNameKey:  "app.kubernetes.io/name",
		AppNameVal:  "demo",
		InstanceKey: "app.kubernetes.io/instance",
	}, "inst", "storage")
	if got[platform.LabelRole] != "storage" {
		t.Fatalf("role label: %v", got)
	}
}
