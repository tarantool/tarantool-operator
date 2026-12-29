package failure_test

import (
	"strings"
	"testing"

	"tarantool-operator/pkg/sdk/config"
	"tarantool-operator/pkg/sdk/failure"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

func TestEmittedReasonsHaveAFix(t *testing.T) {
	t.Parallel()
	for _, reason := range failure.Reasons() {
		if failure.FixFor(reason) == "" {
			t.Errorf("reason %q has no fix", reason)
		}
	}
	if len(failure.Reasons()) < 6 {
		t.Fatalf("catalog shrank: %v", failure.Reasons())
	}
}

func TestInvalidConfigReasonMatchesConfigPackage(t *testing.T) {
	t.Parallel()
	if failure.ReasonInvalidConfig != config.InvalidConfigReason {
		t.Fatalf("failure %q, config %q", failure.ReasonInvalidConfig, config.InvalidConfigReason)
	}
}

func TestBuild(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		reason   string
		detail   string
		refs     []sdktypes.ObjectRef
		wantMsg  string
		wantFix  string
		wantKind string
		wantName string
	}{
		{
			name: "catalog fix", reason: failure.ReasonWorkloadFailed, detail: "create pod: boom",
			wantMsg: "create pod: boom", wantFix: failure.FixFor(failure.ReasonWorkloadFailed),
		},
		{
			name: "embedded fix wins", reason: failure.ReasonWorkloadFailed, detail: "bad toleration; fix: use Equal",
			wantMsg: "bad toleration", wantFix: "use Equal",
		},
		{
			name: "unknown reason has no fix", reason: "Whatever", detail: "x",
			wantMsg: "x", wantFix: "",
		},
		{
			name: "first ref names the object", reason: failure.ReasonWorkloadFailed, detail: "x",
			refs:    []sdktypes.ObjectRef{{Kind: "Pod", Name: "s-0-0"}, {Kind: "PersistentVolumeClaim", Name: "data-s-0-0"}},
			wantMsg: "x", wantFix: failure.FixFor(failure.ReasonWorkloadFailed), wantKind: "Pod", wantName: "s-0-0",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := failure.Build(tc.reason, tc.detail, tc.refs...)
			if got.Reason != tc.reason || got.Message != tc.wantMsg || got.Fix != tc.wantFix ||
				got.ObjectKind != tc.wantKind || got.ObjectName != tc.wantName {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestBuildCapsLongMessages(t *testing.T) {
	t.Parallel()
	got := failure.Build(failure.ReasonWorkloadFailed, strings.Repeat("a", 10000))
	if len(got.Message) > failure.MaxMessageLen+3 {
		t.Fatalf("message length %d", len(got.Message))
	}
	if !strings.HasSuffix(got.Message, "...") {
		t.Fatal("a capped message must end with an ellipsis marker")
	}
}
