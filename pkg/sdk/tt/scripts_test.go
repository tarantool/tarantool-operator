package tt

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"testing"
)

func TestClientUserNameAndRouterURI(t *testing.T) {
	creds := sdktypes.CredentialsRuntime{
		ClientUser:       "u",
		ClientSecretName: "cred",
		ClientSecretKey:  "password",
	}
	if got := ClientUserName(creds); got != "u" {
		t.Fatalf("name=%s", got)
	}
	uri := RouterURI("u", "p", "ns")
	if uri != "u:p@routers-001-0.routers-001.ns.svc.cluster.local:3301" {
		t.Fatalf("uri=%s", uri)
	}
}

func TestClientPasswordSecretRefNilPaths(t *testing.T) {
	if ClientPasswordSecretRef(sdktypes.CredentialsRuntime{}) != nil {
		t.Fatal("empty creds")
	}
	if ClientUserName(sdktypes.CredentialsRuntime{}) != "client" {
		t.Fatal("default name")
	}
	if ClientUserName(sdktypes.CredentialsRuntime{ClientUser: ""}) != "client" {
		t.Fatal("empty name defaults to client")
	}
	creds := sdktypes.CredentialsRuntime{
		ClientUser:       "u",
		ClientSecretName: "s",
		ClientSecretKey:  "password",
	}
	if got := ClientPasswordSecretRef(creds); got == nil || got.Name != "s" {
		t.Fatalf("got=%v", got)
	}
	if got := ClientPasswordSecretRef(creds); got.Key != "password" {
		t.Fatalf("key=%v", got.Key)
	}
}

func TestRouterURIWithoutPassword(t *testing.T) {
	uri := RouterURI("client", "", "ns")
	if uri != "client@routers-001-0.routers-001.ns.svc.cluster.local:3301" {
		t.Fatalf("uri=%s", uri)
	}
}

func TestScriptsContainTT(t *testing.T) {
	if !strings.Contains(SpacesScript(`[{"name":"x"}]`), "box.schema.space.create") {
		t.Fatal("spaces script missing create")
	}
	if strings.Contains(SpacesScript(`[{"name":"x","indexes":[{"name":"pk"}]}]`), "create_index") {
		t.Fatal("spaces script must not invent index application yet")
	}
	if !strings.Contains(BackupMemberScript(), "box.backup.start") {
		t.Fatal("backup member script missing box.backup")
	}
	if !strings.Contains(BackupOrchestrateScript(), "tt_ssl_args") {
		t.Fatal("backup orchestrate script missing TLS helpers")
	}
	if !strings.Contains(BackupOrchestrateScript(), "backup-member.sh") {
		t.Fatal("backup orchestrate missing member fan-out")
	}
	orch := BackupOrchestrateScript()
	if !strings.Contains(orch, "\n        - name: scripts\n          configMap:") {
		t.Fatal("backup orchestrate vol_yaml indent broken")
	}
	if !strings.Contains(orch, "\n            - name: scripts\n              mountPath: /scripts") {
		t.Fatal("backup orchestrate mount_yaml indent broken")
	}
	if strings.Contains(orch, "persistentVolumeClaim") {
		t.Fatal("backup orchestrate member Jobs must not mount storage PVCs")
	}
}

func TestRestoreScriptCNTDBNotSTS(t *testing.T) {
	s := RestoreScript()
	for _, want := range []string{"RESTORE_SHARD", "storage-", "rclone", "INSTANCE", "runs/"} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q", want)
		}
	}
	if strings.Contains(s, "kubectl scale statefulset") {
		t.Fatal("cntdb restore must not scale STS")
	}
}

func TestRestoreCredsScript(t *testing.T) {
	s := RestoreCredsScript()
	for _, want := range []string{"TT_ADMIN_CRED", "box.ctl.promote", "EXTRA_USER_BINDINGS", "CLIENT_USER", "passwd"} {
		if !strings.Contains(s, want) {
			t.Fatalf("restore_creds missing %q", want)
		}
	}
	if strings.Contains(s, "passwd_vkdata") {
		t.Fatal("must not hardcode vkdata")
	}
}

func TestBackupOrchestrateMountsTLSOnMemberJobs(t *testing.T) {
	t.Parallel()
	s := BackupOrchestrateScript()
	if !strings.Contains(s, "TLS_SECRET") || !strings.Contains(s, "tarantool-tls") {
		t.Fatal("orchestrate must mount TLS secret on member Jobs when TT_SSL_CA is set")
	}
	if !strings.Contains(s, "MEMBER_SCHED_YAML") || !strings.Contains(s, "sched_block") {
		t.Fatal("orchestrate must inject MEMBER_SCHED_YAML into member Jobs")
	}
}

func TestEmbeddedPodScripts(t *testing.T) {
	t.Parallel()
	pre := ElectionPreStopScript()
	if !strings.Contains(pre, "box.ctl.demote()") || !strings.HasPrefix(pre, "#!") {
		t.Fatalf("election preStop: %q", pre)
	}
}

func TestShellCommandHelpers(t *testing.T) {
	t.Parallel()
	if got := ShellFileCommand("/scripts/restore.sh", RestoreScript()); len(got) != 2 || got[0] != "/bin/sh" || got[1] != "/scripts/restore.sh" {
		t.Fatalf("file restore: %#v", got)
	}
	if got := ShellFileCommand("/scripts/x.sh", BackupOrchestrateScript()); len(got) != 2 || got[0] != "/bin/bash" {
		t.Fatalf("file backup: %#v", got)
	}
	inline := "echo ok"
	if got := ShellInlineCommand(inline); len(got) != 3 || got[0] != "/bin/sh" || got[2] != inline {
		t.Fatalf("inline: %#v", got)
	}
	if got := ShellInlineEvalCommand(ExtReplicationScript()); len(got) != 3 || got[0] != "/bin/bash" || got[1] != "-ec" {
		t.Fatalf("inline eval: %#v", got)
	}
}

func TestAssembledScriptsLeadWithShebang(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"orchestrate", BackupOrchestrateScript(), "/bin/bash"},
		{"member", BackupMemberScript(), "/bin/bash"},
		{"restore", RestoreScript(), "/bin/sh"},
		{"restore-creds", RestoreCredsScript(), "/bin/sh"},
		{"extrepl", ExtReplicationScript(), "/bin/bash"},
	}
	for _, tc := range cases {
		if !strings.HasPrefix(tc.body, "#!") {
			t.Fatalf("%s: missing shebang prefix", tc.name)
		}
		if got := ShellInterp(tc.body); got != tc.want {
			t.Fatalf("%s: ShellInterp=%s want %s", tc.name, got, tc.want)
		}
	}
}

func TestStripTakeShebangEdges(t *testing.T) {
	t.Parallel()
	if stripShebang("no shebang\n") != "no shebang\n" {
		t.Fatal("passthrough")
	}
	if stripShebang("#!/bin/sh\nbody") != "body" {
		t.Fatal("strip")
	}
	shebang, rest := takeShebang("#!/usr/bin/env bash\nrest")
	if shebang != "#!/usr/bin/env bash\n" || rest != "rest" {
		t.Fatalf("%q %q", shebang, rest)
	}
	s, r := takeShebang("plain")
	if s != "#!/bin/sh\n" || r != "plain" {
		t.Fatalf("%q %q", s, r)
	}
	if stripShebang("#!/bin/sh") != "" {
		t.Fatal("strip no newline")
	}
	if ShellInterp("#!/bin/bash\nx") != "/bin/bash" {
		t.Fatal("interp bash")
	}
	if ShellInterp("nope") != "/bin/sh" {
		t.Fatal("interp default")
	}
}

// A failed member backup used to leave box.backup running on the instance, and
// every later backup then failed with "already in progress". Run the script
// against a fake tt that returns no file list, and check that it stops the
// backup on the way out and does not print the password.
func TestBackupMemberScript_StopsBackupWhenItFails(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls.log")
	fake := "#!/bin/sh\ncat >> " + calls + "\necho \"$@\" >> " + calls + "\necho 'connect refused for tcp://user:s3cret@host' >&2\n"
	for _, tool := range []string{"tt", "kubectl", "rclone"} {
		if err := os.WriteFile(filepath.Join(dir, tool), []byte(fake), 0o755); err != nil { //nolint:gosec // test stub must be executable
			t.Fatal(err)
		}
	}
	script := filepath.Join(dir, "member.sh")
	if err := os.WriteFile(script, []byte(BackupMemberScript()), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(context.Background(), "/bin/sh", script)
	cmd.Env = []string{
		"PATH=" + dir + ":" + os.Getenv("PATH"), "HOME=" + dir,
		"INSTANCE=demo", "NAMESPACE=ns", "BUCKET=bucket", "BACKUP_MODE=box", "RUN_ID=r1",
		"BACKUP_SHARD=0", "BACKUP_REPLICA=0", "BACKUP_POD=storages-001-0", "BACKUP_HEADLESS=storages-001",
		"TT_USER=user", "TT_PASSWORD=s3cret",
	}
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("a backup with no file list must fail:\n%s", out)
	}
	logged, _ := os.ReadFile(calls)
	if !strings.Contains(string(logged), "box.backup.stop") {
		t.Fatalf("box.backup.stop was never sent, calls:\n%s", logged)
	}
	if strings.Contains(string(out), "s3cret") {
		t.Fatalf("the password leaked into the job log:\n%s", out)
	}
	if !strings.Contains(string(out), "connect refused") {
		t.Fatalf("the tt error was not shown:\n%s", out)
	}
}

func TestBackupScripts_DoNotCreateTheBucket(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"member":      BackupMemberScript(),
		"orchestrate": BackupOrchestrateScript(),
		"restore":     RestoreScript(),
	} {
		if !strings.Contains(body, `RCLONE_S3_NO_CHECK_BUCKET="${RCLONE_S3_NO_CHECK_BUCKET:-true}"`) {
			t.Fatalf("%s: rclone may try to create the bucket", name)
		}
	}
}

// The console socket of an instance lives under the image working directory.
// A wrong default makes the post-restore credentials Job wait until it times out.
func TestRestoreCredsScript_DefaultSocketDirMatchesTheImage(t *testing.T) {
	t.Parallel()
	if !strings.Contains(RestoreCredsScript(), `${TARANTOOL_RUN_DIR:-/opt/tarantool/var/run}`) {
		t.Fatal("the default run directory must be /opt/tarantool/var/run")
	}
}
