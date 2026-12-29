package workload

import (
	"context"
	"testing"

	"tarantool-operator/pkg/sdk/cluster"
)

type otherEnsurer struct{}

func (otherEnsurer) ReconcileAll(context.Context, *cluster.Handle) error { return nil }
func (otherEnsurer) IsWorkloadsIncomplete() bool                         { return false }

func TestReconcilerOf(t *testing.T) {
	t.Parallel()
	wr := &Reconciler{}
	cases := []struct {
		name string
		in   any
		want *Reconciler
	}{
		{"reconciler", wr, wr},
		{"cluster ensurer", &ClusterEnsurer{Reconciler: wr}, wr},
		{"nil cluster ensurer", (*ClusterEnsurer)(nil), nil},
		{"nil reconciler", (*Reconciler)(nil), nil},
		{"cluster ensurer without reconciler", &ClusterEnsurer{}, nil},
		{"nil value", nil, nil},
		{"unrelated ensurer", otherEnsurer{}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := ReconcilerOf(tc.in); got != tc.want {
				t.Fatalf("ReconcilerOf(%s) = %p, want %p", tc.name, got, tc.want)
			}
		})
	}
}
