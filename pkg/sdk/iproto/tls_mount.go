package iproto

import (
	"os"
	"path/filepath"
	"strings"

	sdkmeta "tarantool-operator/pkg/sdk/meta"
)

// PodTLSFromMount returns TLS config from a mounted server TLS Secret (in-pod).
// Returns nil when the mount is absent (plain TCP).
func PodTLSFromMount(mountPath string) *TLSConfig {
	mountPath = strings.TrimSuffix(strings.TrimSpace(mountPath), "/")
	if mountPath == "" {
		mountPath = sdkmeta.TLSMountPath
	}
	cert := filepath.Join(mountPath, "tls.crt")
	if _, err := os.Stat(cert); err != nil {
		return nil
	}
	ca := cert
	if _, err := os.Stat(filepath.Join(mountPath, "ca.crt")); err == nil {
		ca = filepath.Join(mountPath, "ca.crt")
	}
	key := filepath.Join(mountPath, "tls.key")
	if _, err := os.Stat(key); err != nil {
		return nil
	}
	return &TLSConfig{
		Enabled:  true,
		CaFile:   ca,
		CertFile: cert,
		KeyFile:  key,
	}
}
