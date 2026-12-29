package backup

import (
	"fmt"
	"strings"
	sdknaming "tarantool-operator/pkg/sdk/naming"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/topology"
)

// StorageMember is one backup/restore target (pod + shard/replica indices for S3 paths).
type StorageMember struct {
	PodName     string
	HeadlessSvc string
	Shard       int
	Replica     int
}

// EnumerateStorageMembers lists storage pods for backup/restore Jobs.
func EnumerateStorageMembers(h *cluster.Handle) ([]StorageMember, error) {
	if h == nil {
		return nil, fmt.Errorf("handle required")
	}
	shards, rf := topology.StorageShardsRF(h.Plat.Topology)
	if shards < 1 || rf < 1 {
		return nil, fmt.Errorf("storage topology required in spec.config.groups")
	}
	out := make([]StorageMember, 0, shards*rf)
	for s := 0; s < shards; s++ {
		for r := 0; r < rf; r++ {
			pod, headless := sdknaming.StoragePod(s, r)
			out = append(out, StorageMember{
				PodName:     pod,
				HeadlessSvc: headless,
				Shard:       s,
				Replica:     r,
			})
		}
	}
	return out, nil
}

// BootstrapStoragePod returns the first storage pod used for restore-creds console.
func BootstrapStoragePod(h *cluster.Handle) string {
	members, err := EnumerateStorageMembers(h)
	if err != nil {
		// A cluster without a storage topology still has a first pod name.
		return firstStoragePod()
	}
	if len(members) == 0 {
		return firstStoragePod()
	}
	return members[0].PodName
}

func firstStoragePod() string {
	pod, _ := sdknaming.StoragePod(0, 0)
	return pod
}

// BackupTargetsEnv encodes backup targets for the orchestrator script.
// Format: pod:headless:shard:replica;...
func BackupTargetsEnv(members []StorageMember) string {
	if len(members) == 0 {
		return ""
	}
	parts := make([]string, 0, len(members))
	for _, m := range members {
		parts = append(parts, fmt.Sprintf("%s:%s:%d:%d", m.PodName, m.HeadlessSvc, m.Shard, m.Replica))
	}
	return strings.Join(parts, ";")
}
