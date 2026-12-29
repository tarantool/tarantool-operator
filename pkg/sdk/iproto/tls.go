package iproto

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"tarantool-operator/pkg/sdk/cluster"
	sdknaming "tarantool-operator/pkg/sdk/naming"
)

// TLSConfig holds on-disk TLS paths for go-tlsdialer (call Release for temp dirs).
type TLSConfig struct {
	Enabled  bool
	CaFile   string
	CertFile string
	KeyFile  string
	release  func()
}

// Release removes temporary TLS material.
func (t *TLSConfig) Release() {
	if t != nil && t.release != nil {
		t.release()
		t.release = nil
	}
}

// LoadTLS loads server CA from the cluster TLS Secret when TLS is enabled.
func LoadTLS(ctx context.Context, c client.Client, h *cluster.Handle) (*TLSConfig, error) {
	if h == nil || !h.Plat.TLS.Enabled {
		return nil, nil
	}
	name := serverTLSSecretName(h)
	sec := &corev1.Secret{}
	if err := c.Get(ctx, types.NamespacedName{Namespace: h.Namespace(), Name: name}, sec); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, fmt.Errorf("tls secret %q not found", name)
		}
		return nil, err
	}
	ca := sec.Data["ca.crt"]
	if len(ca) == 0 {
		ca = sec.Data["tls.crt"]
	}
	if len(ca) == 0 {
		return nil, fmt.Errorf("tls secret %q/%q missing ca.crt", sec.Namespace, sec.Name)
	}
	dir, err := os.MkdirTemp("", "tdb-iproto-tls-*")
	if err != nil {
		return nil, err
	}
	caPath := filepath.Join(dir, "ca.crt")
	if err := os.WriteFile(caPath, ca, 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	return &TLSConfig{
		Enabled: true,
		CaFile:  caPath,
		release: func() { _ = os.RemoveAll(dir) },
	}, nil
}

func serverTLSSecretName(h *cluster.Handle) string {
	if h == nil {
		return ""
	}
	if byo := strings.TrimSpace(h.Plat.TLS.ExistingSecret); byo != "" {
		return byo
	}
	return sdknaming.TLSCertificateSecretName(h.Instance())
}
