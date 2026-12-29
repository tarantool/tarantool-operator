package platform_test

import (
	"testing"

	"tarantool-operator/pkg/sdk/platform"
)

func TestReconciliationPaused(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		ann  map[string]string
		want bool
	}{
		{name: "nil", ann: nil, want: false},
		{name: "absent", ann: map[string]string{"x": "y"}, want: false},
		{name: "enabled", ann: map[string]string{platform.AnnReconciliationLoop: "enabled"}, want: false},
		{name: "disabled", ann: map[string]string{platform.AnnReconciliationLoop: "disabled"}, want: true},
		{name: "wrong case", ann: map[string]string{platform.AnnReconciliationLoop: "Disabled"}, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := platform.ReconciliationPaused(tc.ann); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestReconciliationLoopKeyMatchesDocs(t *testing.T) {
	t.Parallel()
	if platform.AnnReconciliationLoop != "tarantool.example.org/reconciliationLoop" {
		t.Fatalf("key = %q", platform.AnnReconciliationLoop)
	}
}
