package backup

import (
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	"tarantool-operator/pkg/sdk/cluster"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

func TestEnumerateStorageMembers_FromTopology(t *testing.T) {
	h := &cluster.Handle{
		Object: &ttv2alpha1.TtCluster{
			ObjectMeta: metav1.ObjectMeta{Name: "demo", Labels: map[string]string{"app.kubernetes.io/instance": "demo"}},
		},
		Plat: sdktypes.PlatformSpec{
			Topology: sdktypes.TopologySpec{StorageShards: 2, StorageReplicas: 2},
		},
	}
	members, err := EnumerateStorageMembers(h)
	if err != nil {
		t.Fatal(err)
	}
	if len(members) != 4 {
		t.Fatalf("members: got %d want 4", len(members))
	}
	if members[0].PodName != "storages-001-0" {
		t.Fatalf("pod name: %q", members[0].PodName)
	}
	targets := BackupTargetsEnv(members)
	if targets == "" {
		t.Fatal("expected backup targets env")
	}
}

func TestRestoreNeededOpts_StatusOnly(t *testing.T) {
	h := &cluster.Handle{
		Object: &ttv2alpha1.TtCluster{},
		Ops: sdktypes.OpsDesire{
			Restore: sdktypes.RestoreSpec{Enabled: true, Destination: "bk", S3SecretRef: "s3"},
		},
	}
	fp := RestoreFingerprint(h)
	if RestoreNeededOpts(h, RestoreOptions{StatusOnly: true, AppliedFingerprint: fp}) {
		t.Fatal("applied fingerprint should skip restore")
	}
	if !RestoreNeededOpts(h, RestoreOptions{StatusOnly: true}) {
		t.Fatal("empty applied fingerprint should need restore")
	}
}
