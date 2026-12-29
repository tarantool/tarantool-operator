package iproto

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPodTLSFromMount_absent(t *testing.T) {
	if PodTLSFromMount(t.TempDir()) != nil {
		t.Fatal("expected nil without tls.crt")
	}
}

func TestPodTLSFromMount_present(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tls.crt"), []byte("cert"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tls.key"), []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := PodTLSFromMount(dir)
	if cfg == nil || !cfg.Enabled || cfg.CaFile == "" || cfg.CertFile == "" || cfg.KeyFile == "" {
		t.Fatalf("%+v", cfg)
	}
}
