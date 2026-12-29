package workload

import (
	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/topology"
)

func resolveImage(h *cluster.Handle) string {
	if h == nil || h.Plat.Images.App == "" {
		return DefaultImage
	}
	return h.Plat.Images.App
}

func storageVolumeSize(h *cluster.Handle) string {
	if h != nil && h.Plat.Persistence.Size != "" {
		return h.Plat.Persistence.Size
	}
	return DefaultDataSize
}

func storageStorageClass(h *cluster.Handle) string {
	if h == nil {
		return ""
	}
	return h.Plat.Persistence.StorageClassName
}

func walStorageClass(h *cluster.Handle) string {
	if h == nil {
		return ""
	}
	if h.Plat.Persistence.WALStorageClass != "" {
		return h.Plat.Persistence.WALStorageClass
	}
	return storageStorageClass(h)
}

// WalEnabled reports whether a separate WAL PVC is configured for storage pods.
func WalEnabled(h *cluster.Handle) bool {
	return h != nil && h.Plat.Persistence.WALEnabled
}

func walEnabled(h *cluster.Handle) bool { return WalEnabled(h) }

func walVolumeSize(h *cluster.Handle) string {
	if h != nil && h.Plat.Persistence.WALSize != "" {
		return h.Plat.Persistence.WALSize
	}
	return storageVolumeSize(h)
}

func routerDesired(h *cluster.Handle) (int, int, bool) {
	return topology.RouterDesired(h.Plat.Topology)
}
