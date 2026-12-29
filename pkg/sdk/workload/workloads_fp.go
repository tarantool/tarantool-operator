package workload

import (
	"strconv"
	"strings"
	"tarantool-operator/pkg/sdk/cluster"
)

// WorkloadsFingerprint digests Spec fields that change Pod/PVC/Service desired state.
// Observed readiness is intentionally excluded.
// imDefault is the operator --instance-manager-image fallback (may be empty).
func WorkloadsFingerprint(h *cluster.Handle, imDefault string) string {
	if h == nil {
		return ""
	}
	fp := TopologyFingerprint(h)
	fp += ";img=" + resolveImage(h)
	fp += ";cfg=" + strconv.FormatBool(UsesFileConfig(h))
	fp += ";wal=" + strconv.FormatBool(WalEnabled(h))
	fp += ";data=" + storageVolumeSize(h) + "/" + storageStorageClass(h)
	if WalEnabled(h) {
		fp += ";walVol=" + walVolumeSize(h) + "/" + walStorageClass(h)
	}
	if v := resourcesFingerprint(storageResources(h)); v != "" {
		fp += ";storRes=" + v
	}
	if v := resourcesFingerprint(routerResources(h)); v != "" {
		fp += ";rtrRes=" + v
	}
	if v := allPodExtrasFingerprint(h); v != "" {
		fp += ";extras=" + v
	}
	if v := roleAnnotationsFingerprint(h); v != "" {
		fp += ";ann=" + v
	}
	if h.Plat.TLS.Enabled {
		fp += ";tls=" + ServerTLSSecretName(h)
	}
	if pwd := passwordSecretName(h); pwd != "" {
		fp += ";pwd=" + pwd
		if k := strings.TrimSpace(h.Plat.Credentials.ClientSecretKey); k != "" {
			fp += "/" + k
		}
	}
	if img := InstanceManagerImage(imDefault); img != "" {
		fp += ";im=" + img
	}
	return fp
}

func passwordSecretName(h *cluster.Handle) string {
	if n := strings.TrimSpace(h.Plat.Credentials.ClientSecretName); n != "" {
		return n
	}
	return CredentialsSecretName(h)
}
