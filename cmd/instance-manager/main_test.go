package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveIprotoAddr(t *testing.T) {
	t.Setenv("POD_IP", "10.0.0.5")
	t.Setenv("TT_INSTANCE_NAME", "")
	if got := resolveIprotoAddr("auto"); got != "10.0.0.5:3301" {
		t.Fatalf("plain auto: got %q", got)
	}
	if got := resolveIprotoAddr("1.2.3.4:3301"); got != "1.2.3.4:3301" {
		t.Fatalf("explicit: got %q", got)
	}
	dir := t.TempDir()
	for name, body := range map[string]string{"tls.crt": "cert", "tls.key": "key"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("POD_IP", "10.0.0.5")
	t.Setenv("TT_INSTANCE_NAME", "storages-001-0")
	if got := resolveIprotoAddrMount("auto", dir); got != "storages-001-0.storages-001:3301" {
		t.Fatalf("tls auto: got %q", got)
	}
}

func TestInstanceHeadlessService(t *testing.T) {
	if got := instanceHeadlessService("storages-001-0"); got != "storages-001" {
		t.Fatalf("got %q", got)
	}
	if got := instanceHeadlessService("demo"); got != "demo" {
		t.Fatalf("got %q", got)
	}
}

func TestChildStateLifecycle(t *testing.T) {
	t.Parallel()
	st := &childState{}
	if st.aliveSnapshot() {
		t.Fatal("expected not alive")
	}
	st.started(42)
	if !st.aliveSnapshot() || st.snapshot()["pid"] != 42 {
		t.Fatalf("%v", st.snapshot())
	}
	st.exited(fmt.Errorf("boom"), true)
	snap := st.snapshot()
	if snap["alive"] != false || snap["restarts"] != 1 {
		t.Fatalf("%v", snap)
	}
}

func TestNewSupervisedCmdRequiresAbs(t *testing.T) {
	t.Parallel()
	if _, err := newSupervisedCmd(context.Background(), []string{"tarantool"}); err == nil {
		t.Fatal("expected error for relative binary")
	}
	cmd, err := newSupervisedCmd(context.Background(), []string{"/usr/bin/tarantool", "--name", "x"})
	if err != nil {
		t.Fatal(err)
	}
	if cmd.Path != "/usr/bin/tarantool" {
		t.Fatalf("path=%q", cmd.Path)
	}
}

func TestProbeBoxRORequiresCred(t *testing.T) {
	t.Setenv("TT_ADMIN_CRED", "")
	_, err := probeBoxRO(context.Background(), "127.0.0.1:3301")
	if err == nil || !strings.Contains(err.Error(), "TT_ADMIN_CRED") {
		t.Fatalf("err=%v", err)
	}
}

func TestProbeBoxHealthRequiresCred(t *testing.T) {
	t.Setenv("TT_ADMIN_CRED", "")
	_, err := probeBoxHealth(context.Background(), "127.0.0.1:3301")
	if err == nil || !strings.Contains(err.Error(), "TT_ADMIN_CRED") {
		t.Fatalf("err=%v", err)
	}
}

func TestProbeBoxStatusRequiresCred(t *testing.T) {
	t.Setenv("TT_ADMIN_CRED", "")
	_, err := probeBoxStatus(context.Background(), "127.0.0.1:3301")
	if err == nil || !strings.Contains(err.Error(), "TT_ADMIN_CRED") {
		t.Fatalf("err=%v", err)
	}
}
