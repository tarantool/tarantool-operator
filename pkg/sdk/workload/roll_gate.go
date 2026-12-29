package workload

import (
	corev1 "k8s.io/api/core/v1"

	sdknaming "tarantool-operator/pkg/sdk/naming"
)

// rollGate keeps a roll from taking a second pod of one replicaset down while
// another pod is missing, terminating or not Ready. A fresh Reconciler starts
// every reconcile with an empty delete budget, so without the gate a roll would
// delete the next pod as soon as the previous one was recreated, long before
// it serves, and the replicaset would lose quorum.
type rollGate struct {
	down map[string]struct{}
}

func newRollGate(rw ReplicasetWorkload, pods map[string]*corev1.Pod, ordinals []int) *rollGate {
	g := &rollGate{down: map[string]struct{}{}}
	for _, ord := range ordinals {
		name := sdknaming.InstanceName(rw.Name, ord)
		p := pods[name]
		if p == nil || p.DeletionTimestamp != nil || !podReady(p) {
			g.down[name] = struct{}{}
		}
	}
	return g
}

// allow reports whether the named pod may be deleted. A pod that is down
// itself may go: replacing it is the fix, and it holds no serving capacity.
func (g *rollGate) allow(name string) bool {
	for n := range g.down {
		if n != name {
			return false
		}
	}
	return true
}

func (g *rollGate) deleted(name string) {
	g.down[name] = struct{}{}
}
