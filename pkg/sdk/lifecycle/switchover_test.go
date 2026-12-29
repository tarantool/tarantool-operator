package lifecycle_test

import (
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"tarantool-operator/pkg/sdk/instance"
	lifecycle "tarantool-operator/pkg/sdk/lifecycle"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

func TestQuorumPreservedAfterDelete(t *testing.T) {
	t.Parallel()
	shardKey := instance.LabelShard
	mk := func(name, shard, rep string, ready bool) instance.Member {
		p := corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name: name,
				Labels: map[string]string{
					instance.LabelRole:    sdktypes.RoleStorage,
					instance.LabelShard:   shard,
					instance.LabelReplica: rep,
				},
			},
		}
		if ready {
			p.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}
		}
		return instance.Member{Pod: p, Role: sdktypes.RoleStorage}
	}
	snap := instance.Snapshot{
		ByName: map[string]instance.Member{
			"a": mk("a", "0", "0", true),
			"b": mk("b", "0", "1", true),
			"c": mk("c", "0", "2", true),
		},
	}

	if !instance.QuorumPreservedAfterDelete(snap, snap.ByName["a"].Pod, shardKey, 3) {
		t.Fatal("3/3 ready: delete one should preserve quorum")
	}
	snap.ByName["c"] = mk("c", "0", "2", false)
	if instance.QuorumPreservedAfterDelete(snap, snap.ByName["a"].Pod, shardKey, 3) {
		t.Fatal("2/3 ready: delete ready pod would break quorum")
	}
	if !instance.QuorumPreservedAfterDelete(snap, snap.ByName["c"].Pod, shardKey, 3) {
		t.Fatal("2/3 ready: delete not-ready pod should be allowed")
	}
	if !instance.QuorumPreservedAfterDelete(snap, snap.ByName["a"].Pod, shardKey, 1) {
		t.Fatal("RF=1 skips quorum")
	}
}

func TestReplicationUpstreamEvalFollow(t *testing.T) {
	t.Parallel()
	if !strings.Contains(lifecycle.ReplicationUpstreamEval(), "upstream.status == 'follow'") {
		t.Fatalf("eval must check follow status: %q", lifecycle.ReplicationUpstreamEval())
	}
}
