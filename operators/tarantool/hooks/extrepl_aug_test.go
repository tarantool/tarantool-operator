package hooks

import (
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

func TestExtReplFingerprint(t *testing.T) {
	t.Parallel()
	if ExtReplFingerprintFromSpec(nil) != "" {
		t.Fatal("nil spec")
	}
	off := &tarantoolv1alpha1.ExternalReplicationSpec{Enabled: false}
	if ExtReplFingerprintFromSpec(off) != "" {
		t.Fatal("disabled")
	}
	er := &tarantoolv1alpha1.ExternalReplicationSpec{
		Enabled:   true,
		Strategy:  tarantoolv1alpha1.ExtReplStrategySideGroup,
		Mode:      " async ",
		Endpoints: []string{"b:3301", "a:3301"},
	}
	fp1 := ExtReplFingerprintFromSpec(er)
	fp2 := ExtReplFingerprintFromSpec(er)
	if fp1 == "" || fp1 != fp2 {
		t.Fatalf("stable fingerprint: %q %q", fp1, fp2)
	}
	er.Endpoints = []string{"a:3301", "b:3301"}
	if ExtReplFingerprintFromSpec(er) != fp1 {
		t.Fatal("endpoints order must not matter")
	}
}

func TestExtReplPublishFingerprint_Strategies(t *testing.T) {
	t.Parallel()
	if ExtReplPublishFingerprintFromSpec(nil) != "" {
		t.Fatal("nil")
	}
	er := &tarantoolv1alpha1.ExternalReplicationSpec{
		Enabled: true, Strategy: tarantoolv1alpha1.ExtReplStrategyPeerInShard,
		Shards: []tarantoolv1alpha1.ExternalReplicationShard{{
			Shard: 0, Endpoints: []tarantoolv1alpha1.ExternalReplicationEndpoint{{URI: "x:1"}},
		}},
	}
	if ExtReplPublishFingerprintFromSpec(er) == "" {
		t.Fatal("peer-in-shard publishes")
	}
	other := &tarantoolv1alpha1.ExternalReplicationSpec{
		Enabled: true, Strategy: "unknown-strategy",
	}
	if ExtReplPublishFingerprintFromSpec(other) != "" {
		t.Fatal("unknown strategy → no publish fingerprint")
	}
}

func TestExtReplAugmenter_FingerprintExtraAndNilSafe(t *testing.T) {
	t.Parallel()
	a := ExtReplAugmenter{}
	if err := a.AugmentConfig(nil); err != nil {
		t.Fatal(err)
	}
	if err := a.AugmentConfig(map[string]any{}); err != nil {
		t.Fatal(err)
	}
	product := &tarantoolv1alpha1.TarantoolCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "cr", Labels: map[string]string{tarantoolv1alpha1.LabelInstance: "inst"}},
		Spec: tarantoolv1alpha1.TarantoolClusterSpec{
			ExternalReplication: &tarantoolv1alpha1.ExternalReplicationSpec{
				Enabled: true, Strategy: tarantoolv1alpha1.ExtReplStrategySideGroup, Endpoints: []string{"r:3301"},
			},
		},
	}
	aug := NewExtReplAugmenterFromProduct(product)
	if aug.Instance != "inst" {
		t.Fatalf("instance label: %q", aug.Instance)
	}
	if aug.FingerprintExtra() == "" {
		t.Fatal("fingerprint extra")
	}
}

func TestPeerInShardAndSideGroupEdges(t *testing.T) {
	t.Parallel()
	er := &tarantoolv1alpha1.ExternalReplicationSpec{
		Enabled: true, Strategy: tarantoolv1alpha1.ExtReplStrategySideGroup,
		Shards: []tarantoolv1alpha1.ExternalReplicationShard{{
			Shard: 0, Endpoints: []tarantoolv1alpha1.ExternalReplicationEndpoint{{URI: "  "}},
		}},
	}
	if peerInShardInstances(er, "demo", 0, false) != nil {
		t.Fatal("side-group strategy → nil peers")
	}
	er.Strategy = tarantoolv1alpha1.ExtReplStrategyPeerInShard
	if got := peerInShardInstances(er, "demo", 1, true); len(got) != 0 {
		t.Fatalf("wrong shard: %v", got)
	}
	er.Shards[0].Endpoints = []tarantoolv1alpha1.ExternalReplicationEndpoint{
		{URI: "admin@host:3301"},
	}
	peers := peerInShardInstances(er, "demo", 0, true)
	if len(peers) != 1 {
		t.Fatalf("expected one peer, got %v", peers)
	}
	for _, inst := range peers {
		im, _ := inst.(map[string]any)
		iproto, _ := im["iproto"].(map[string]any)
		listen, _ := iproto["listen"].([]any)
		item, _ := listen[0].(map[string]any)
		params, _ := item["params"].(map[string]any)
		if params["transport"] != "ssl" {
			t.Fatal("ssl transport")
		}
	}
	er.Strategy = tarantoolv1alpha1.ExtReplStrategySideGroup
	er.Endpoints = []string{"  ", "peer:3301"}
	ext := sideGroupExternals(er, "demo", false)
	if ext == nil {
		t.Fatalf("side group externals: %+v", ext)
	}
	replicasets, ok := ext["replicasets"].(map[string]any)
	if !ok {
		t.Fatal("replicasets")
	}
	rs, ok := replicasets["replicaset-external-0"].(map[string]any)
	if !ok {
		t.Fatal("replicaset-external-0")
	}
	insts, ok := rs["instances"].(map[string]any)
	if !ok {
		t.Fatal("instances")
	}
	if len(insts) != 1 {
		t.Fatalf("side group externals: %+v", ext)
	}
}

func TestShardIndexFromReplicaset(t *testing.T) {
	t.Parallel()
	if shardIndexFromReplicaset("replicaset-router-0") >= 0 {
		t.Fatal("wrong prefix")
	}
	if shardIndexFromReplicaset("replicaset-storage-x") >= 0 {
		t.Fatal("non-numeric suffix")
	}
	if shardIndexFromReplicaset("replicaset-storage-2") != 2 {
		t.Fatal("valid shard")
	}
}

func TestTDBProductHooks_RemainingMethods(t *testing.T) {
	t.Parallel()
	h := New(sdktypes.ConfigDesire{BootstrapEnabled: true})
	if h.ExtraUsers() != nil {
		t.Fatal("extra users nil")
	}
	if h.ShardingRoles("other") != nil {
		t.Fatal("unknown group roles")
	}
	if got := h.ShardingRoles(sdktypes.GroupStorages); len(got) != 1 || got[0] != "storage" {
		t.Fatalf("sharding roles: %v", got)
	}
	fp := h.ConfigFingerprintExtra()
	if fp != "" {
		t.Fatalf("config fingerprint empty when roles live in config: %q", fp)
	}
}
