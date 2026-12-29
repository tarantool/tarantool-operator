package types_test

import (
	"testing"

	"tarantool-operator/pkg/sdk/platform"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

func TestApplyLifecycleAnnotations(t *testing.T) {
	t.Parallel()
	plat := sdktypes.PlatformSpec{}
	sdktypes.ApplyLifecycleAnnotations(&plat, map[string]string{
		platform.AnnPrimaryUpdateMethod: "recreate",
		platform.AnnMetricsService:      "true",
		platform.AnnServiceMonitor:      "true",
	})
	if plat.PrimaryUpdateMethod != "restart" {
		t.Fatalf("recreate maps to restart: %q", plat.PrimaryUpdateMethod)
	}
	if !plat.ManagedServices.Metrics.Enabled || !plat.ManagedServices.ServiceMonitor.Enabled {
		t.Fatal("observability flags")
	}
}

func TestApplyLifecycleAnnotations_ScaleDown(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		ann  map[string]string
		want string
	}{
		{name: "none", ann: map[string]string{}, want: ""},
		{name: "force policy", ann: map[string]string{platform.AnnScaleDownPolicy: "Force"}, want: "Force"},
		{name: "forbid policy", ann: map[string]string{platform.AnnScaleDownPolicy: "Forbid"}, want: "Forbid"},
		{name: "allow annotation", ann: map[string]string{platform.AnnAllowScaleDown: "true"}, want: "Force"},
		{
			name: "allow annotation beats forbid",
			ann:  map[string]string{platform.AnnScaleDownPolicy: "Forbid", platform.AnnAllowScaleDown: "true"},
			want: "Force",
		},
		{name: "allow false is ignored", ann: map[string]string{platform.AnnAllowScaleDown: "false"}, want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			plat := sdktypes.PlatformSpec{}
			// The map must be non-empty for the helper to run, so keep a marker key.
			ann := map[string]string{"marker": "x"}
			for k, v := range tc.ann {
				ann[k] = v
			}
			sdktypes.ApplyLifecycleAnnotations(&plat, ann)
			if plat.ScaleDownPolicy != tc.want {
				t.Fatalf("ScaleDownPolicy = %q, want %q", plat.ScaleDownPolicy, tc.want)
			}
		})
	}
}
