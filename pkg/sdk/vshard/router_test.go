package vshard

import "testing"

// vshard.router.info().status is a number: 0 green, 1 yellow, 2 orange, 3 red.
// The wait read it as a string, failed on every poll and spent five minutes
// per pass before it gave up, which blocked the whole cluster reconcile.
func TestRouterStatusFromEval(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		raw  any
		want string
	}{
		{"green as uint64 in a result list", []any{uint64(0)}, "green"},
		{"yellow as int64", int64(1), "yellow"},
		{"orange as int8", int8(2), "orange"},
		{"red as float64", float64(3), "red"},
		{"already a string", []any{"green"}, "green"},
		{"nothing", []any{}, "unknown"},
		{"a type the decoder does not produce", struct{}{}, "unknown"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := routerStatusFromEval(tc.raw); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRouterStatusActive_GreenAndYellowServeTraffic(t *testing.T) {
	t.Parallel()
	for status, want := range map[string]bool{"green": true, "yellow": true, "orange": false, "red": false} {
		if got := routerStatusActive(status); got != want {
			t.Fatalf("routerStatusActive(%q) = %v, want %v", status, got, want)
		}
	}
}
