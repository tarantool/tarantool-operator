package iproto

import (
	"testing"
)

func TestEvalBool(t *testing.T) {
	cases := []struct {
		in   any
		want bool
		ok   bool
	}{
		{true, true, true},
		{false, false, true},
		{[]any{true}, true, true},
		{[]any{[]any{false}}, false, true},
		{"x", false, false},
	}
	for _, tc := range cases {
		got, err := evalBool(tc.in)
		if tc.ok && err != nil {
			t.Fatalf("%#v: %v", tc.in, err)
		}
		if tc.ok && got != tc.want {
			t.Fatalf("%#v: got %v want %v", tc.in, got, tc.want)
		}
	}
}

func TestPodAddress(t *testing.T) {
	got := PodAddress("storages-001-0", "storages-001", "ns", 3301)
	want := "storages-001-0.storages-001.ns.svc.cluster.local:3301"
	if got != want {
		t.Fatalf("got %q", got)
	}
}
