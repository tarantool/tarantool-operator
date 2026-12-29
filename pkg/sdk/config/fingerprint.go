package config

import (
	"fmt"
	"strings"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/topology"
)

func topologyFingerprint(h *cluster.Handle) string {
	topo := h.Plat.Topology
	ss, sr := topology.StorageShardsRF(topo)
	rs, rr, re := topology.RouterDesired(topo)
	base := fmt.Sprintf("storage=%dx%d;router=%dx%d;en=%v", ss, sr, rs, rr, re)
	if names := sortedExtraUserNames(h); len(names) > 0 {
		base += ";users=" + strings.Join(names, ",")
	}
	return base
}

// TopologyFingerprint digests topology + credential user names for bootstrap gates.
func TopologyFingerprint(h *cluster.Handle) string {
	return topologyFingerprint(h)
}

// ConfigPublishFingerprint gates config publish from a stable digest of config collectors.
func ConfigPublishFingerprint(h *cluster.Handle) string {
	if h == nil {
		return ""
	}
	src, err := configCollectors(h, h.Hooks)
	if err != nil {
		return ""
	}
	if len(src) == 0 {
		return ""
	}
	digests := make([]namedMapDigest, 0, len(src))
	for _, item := range src {
		digests = append(digests, namedMapDigest{name: item.Name, data: item.Data})
	}
	return stableCollectorDigest(digests)
}
