package hooks

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
	"tarantool-operator/pkg/sdk/config"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

// ExtReplAugmenter injects ExternalReplication peers into config.yml (product-only).
type ExtReplAugmenter struct {
	ER       *tarantoolv1alpha1.ExternalReplicationSpec
	Instance string
}

var _ sdktypes.ConfigAugmenter = ExtReplAugmenter{}

// NewExtReplAugmenterFromProduct builds a ConfigAugmenter for multi-CR TarantoolCluster (nil-safe).
func NewExtReplAugmenterFromProduct(product *tarantoolv1alpha1.TarantoolCluster) ExtReplAugmenter {
	inst := ""
	var er *tarantoolv1alpha1.ExternalReplicationSpec
	if product != nil {
		inst = product.Name
		if product.Labels != nil {
			if v := product.Labels[tarantoolv1alpha1.LabelInstance]; v != "" {
				inst = v
			}
		}
		er = product.Spec.ExternalReplication
	}
	return ExtReplAugmenter{ER: er, Instance: inst}
}

func (a ExtReplAugmenter) AugmentConfig(doc map[string]any) error {
	if doc == nil || a.ER == nil {
		return nil
	}
	ssl := config.TLSEnabledFromDoc(doc)
	er := a.ER
	if !er.Enabled {
		return nil
	}
	groups, _ := doc["groups"].(map[string]any)
	if groups == nil {
		return nil
	}
	strategy := tarantoolv1alpha1.ExtReplStrategyResolved(er)
	switch strategy {
	case tarantoolv1alpha1.ExtReplStrategyPeerInShard:
		storages, _ := groups["storages"].(map[string]any)
		if storages == nil {
			return nil
		}
		replicasets, _ := storages["replicasets"].(map[string]any)
		if replicasets == nil {
			return nil
		}
		for rsName, rawRS := range replicasets {
			rs, _ := rawRS.(map[string]any)
			if rs == nil {
				continue
			}
			shard := shardIndexFromReplicaset(rsName)
			if shard < 0 {
				continue
			}
			insts, _ := rs["instances"].(map[string]any)
			if insts == nil {
				insts = map[string]any{}
				rs["instances"] = insts
			}
			for name, inst := range peerInShardInstances(a.ER, a.Instance, shard, ssl) {
				insts[name] = inst
			}
		}
	case tarantoolv1alpha1.ExtReplStrategySideGroup:
		if ext := sideGroupExternals(a.ER, a.Instance, ssl); ext != nil {
			groups["external"] = ext
		}
	}
	return nil
}

func (a ExtReplAugmenter) FingerprintExtra() string {
	return ExtReplPublishFingerprintFromSpec(a.ER)
}

// ExtReplFingerprintFromSpec digests externalReplication desired state.
func ExtReplFingerprintFromSpec(er *tarantoolv1alpha1.ExternalReplicationSpec) string {
	if er == nil || !er.Enabled {
		return ""
	}
	var b strings.Builder
	b.WriteString(tarantoolv1alpha1.ExtReplStrategyResolved(er))
	b.WriteByte('|')
	b.WriteString(strings.TrimSpace(er.Mode))
	b.WriteByte('|')
	eps := append([]string{}, er.Endpoints...)
	sort.Strings(eps)
	b.WriteString(strings.Join(eps, ","))
	for _, sh := range er.Shards {
		b.WriteString(fmt.Sprintf(";s%d=", sh.Shard))
		parts := make([]string, 0, len(sh.Endpoints))
		for _, ep := range sh.Endpoints {
			parts = append(parts, strings.TrimSpace(ep.Name)+"@"+strings.TrimSpace(ep.URI))
		}
		sort.Strings(parts)
		b.WriteString(strings.Join(parts, ","))
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:8])
}

// ExtReplPublishFingerprintFromSpec returns publish fingerprint for externalReplication spec.
func ExtReplPublishFingerprintFromSpec(er *tarantoolv1alpha1.ExternalReplicationSpec) string {
	if er == nil || !er.Enabled {
		return ""
	}
	strategy := tarantoolv1alpha1.ExtReplStrategyResolved(er)
	if strategy != tarantoolv1alpha1.ExtReplStrategyPeerInShard && strategy != tarantoolv1alpha1.ExtReplStrategySideGroup {
		return ""
	}
	return ExtReplFingerprintFromSpec(er)
}

func peerInShardInstances(er *tarantoolv1alpha1.ExternalReplicationSpec, instance string, shard int, ssl bool) map[string]any {
	if er == nil || !er.Enabled || tarantoolv1alpha1.ExtReplStrategyResolved(er) != tarantoolv1alpha1.ExtReplStrategyPeerInShard {
		return nil
	}
	out := map[string]any{}
	for _, sh := range er.Shards {
		if sh.Shard != shard {
			continue
		}
		for i, ep := range sh.Endpoints {
			uri := hostPortFromEndpointURI(ep.URI)
			if uri == "" {
				continue
			}
			name := strings.TrimSpace(ep.Name)
			if name == "" {
				name = fmt.Sprintf("%s-ext-storage-%d-%d", instance, shard, i)
			}
			out[name] = config.InstanceDocMap(uri, ssl)
		}
	}
	return out
}

func sideGroupExternals(er *tarantoolv1alpha1.ExternalReplicationSpec, instance string, ssl bool) map[string]any {
	if er == nil || !er.Enabled || tarantoolv1alpha1.ExtReplStrategyResolved(er) != tarantoolv1alpha1.ExtReplStrategySideGroup {
		return nil
	}
	if len(er.Endpoints) == 0 {
		return nil
	}
	insts := map[string]any{}
	for i, raw := range er.Endpoints {
		uri := hostPortFromEndpointURI(raw)
		if uri == "" {
			continue
		}
		name := fmt.Sprintf("%s-ext-%d", instance, i)
		insts[name] = config.InstanceDocMap(uri, ssl)
	}
	if len(insts) == 0 {
		return nil
	}
	return map[string]any{
		"replicasets": map[string]any{
			"replicaset-external-0": map[string]any{"instances": insts},
		},
	}
}

func hostPortFromEndpointURI(uri string) string {
	uri = strings.TrimSpace(uri)
	if i := strings.LastIndex(uri, "@"); i >= 0 {
		return uri[i+1:]
	}
	return uri
}

func shardIndexFromReplicaset(name string) int {
	const prefix = "replicaset-storage-"
	if !strings.HasPrefix(name, prefix) {
		return -1
	}
	var n int
	if _, err := fmt.Sscanf(name[len(prefix):], "%d", &n); err != nil {
		return -1
	}
	return n
}
