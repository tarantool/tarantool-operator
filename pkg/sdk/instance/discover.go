// Package instance provides Tarantool role awareness (primary/replica).
package instance

import (
	"context"
	"sort"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"tarantool-operator/pkg/sdk/cluster"
	sdknaming "tarantool-operator/pkg/sdk/naming"
)

// Snapshot is observed instance topology for upgrade/rebalance decisions.
type Snapshot struct {
	Primaries []string
	Replicas  []string
	ByName    map[string]Member
}

// Member is one storage (or router) pod with role metadata.
type Member struct {
	Pod     corev1.Pod
	Primary bool
	Shard   int
	Replica int
	Role    string // storage|router|...
}

// Discover lists owned pods and classifies primaries.
// Order of truth: LabelVShardRole, then replica index 0.
func Discover(ctx context.Context, c client.Client, h *cluster.Handle) (Snapshot, error) {
	instance := h.Instance()
	match := map[string]string{}
	if h.Labels.AppNameKey != "" {
		match[h.Labels.AppNameKey] = h.Labels.AppNameVal
	}
	if h.Labels.InstanceKey != "" {
		match[h.Labels.InstanceKey] = instance
	}
	var pods corev1.PodList
	if err := c.List(ctx, &pods, client.InNamespace(h.Namespace()), client.MatchingLabels(match)); err != nil {
		return Snapshot{}, err
	}

	roleKey := h.Labels.RoleKey()
	shardKey := h.Labels.ShardKey()
	replicaKey := h.Labels.ReplicaKey()

	snap := Snapshot{ByName: map[string]Member{}}
	for i := range pods.Items {
		p := pods.Items[i]
		if !metav1.IsControlledBy(&p, h.Object) && h.Object.GetUID() != "" {
			if p.Labels[roleKey] == "" {
				continue
			}
		}
		role := p.Labels[roleKey]
		shard := sdknaming.AtoiLabel(p.Labels[shardKey])
		rep := sdknaming.AtoiLabel(p.Labels[replicaKey])
		primary := isPrimary(&p, role, rep)
		m := Member{Pod: p, Primary: primary, Shard: shard, Replica: rep, Role: role}
		snap.ByName[p.Name] = m
		if role != RoleStorage {
			continue
		}
		if primary {
			snap.Primaries = append(snap.Primaries, p.Name)
		} else {
			snap.Replicas = append(snap.Replicas, p.Name)
		}
	}
	sort.Strings(snap.Primaries)
	sort.Strings(snap.Replicas)
	return snap, nil
}

func isPrimary(p *corev1.Pod, role string, replicaIdx int) bool {
	if role != RoleStorage {
		return false
	}
	switch p.Labels[LabelVShardRole] {
	case VShardRolePrimary:
		return true
	case VShardRoleReplica:
		return false
	}
	return replicaIdx == 0
}

// IsPrimary reports whether a pod name is a designated primary.
func (s Snapshot) IsPrimary(name string) bool {
	m, ok := s.ByName[name]
	return ok && m.Primary
}
