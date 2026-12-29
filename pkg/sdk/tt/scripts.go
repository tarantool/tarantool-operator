package tt

import (
	"embed"
	"fmt"
	"strings"
	"sync"
	sdknaming "tarantool-operator/pkg/sdk/naming"

	corev1 "k8s.io/api/core/v1"

	sdktypes "tarantool-operator/pkg/sdk/types"
)

const DefaultAppPort = int32(3301)

// DefaultTLSMountPath matches the server TLS mount (cert-manager / BYO Secret).
const DefaultTLSMountPath = "/etc/tarantool/tls"

//go:embed scripts/*.sh
var scriptFS embed.FS

var (
	scriptOnce sync.Once
	scriptLib  string
	scriptBody map[string]string
)

func loadScripts() {
	scriptOnce.Do(func() {
		scriptBody = make(map[string]string)
		entries, err := scriptFS.ReadDir("scripts")
		if err != nil {
			panic("tt: embed scripts: " + err.Error())
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			b, err := scriptFS.ReadFile("scripts/" + e.Name())
			if err != nil {
				panic("tt: read " + e.Name() + ": " + err.Error())
			}
			scriptBody[e.Name()] = string(b)
		}
		lib, ok := scriptBody["lib_ssl.sh"]
		if !ok {
			panic("tt: missing scripts/lib_ssl.sh")
		}
		scriptLib = strings.TrimSpace(lib) + "\n"
	})
}

func mustScript(name string) string {
	loadScripts()
	body, ok := scriptBody[name]
	if !ok {
		panic("tt: missing scripts/" + name)
	}
	return body
}

// stripShebang drops a leading #! line (libs / concat order).
func stripShebang(s string) string {
	if !strings.HasPrefix(s, "#!") {
		return s
	}
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[i+1:]
	}
	return ""
}

// takeShebang returns the script shebang (default #!/bin/sh) and the rest of the body.
func takeShebang(s string) (string, string) {
	if strings.HasPrefix(s, "#!") {
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			return s[:i+1], s[i+1:]
		}
		return s + "\n", ""
	}
	return "#!/bin/sh\n", s
}

// ShellInterp returns /bin/bash or /bin/sh from a script's shebang (default sh).
func ShellInterp(script string) string {
	line := script
	if i := strings.IndexByte(script, '\n'); i >= 0 {
		line = script[:i]
	}
	if strings.Contains(line, "bash") {
		return "/bin/bash"
	}
	return "/bin/sh"
}

// ShellFileCommand runs scriptPath with the interpreter implied by scriptBody's shebang.
func ShellFileCommand(scriptPath, scriptBody string) []string {
	return []string{ShellInterp(scriptBody), scriptPath}
}

// ShellInlineCommand runs scriptBody with -c using the interpreter from its shebang (default sh).
func ShellInlineCommand(scriptBody string) []string {
	return []string{ShellInterp(scriptBody), "-c", scriptBody}
}

// ShellInlineEvalCommand runs scriptBody with -ec (errexit) for Job-style one-shots.
func ShellInlineEvalCommand(scriptBody string) []string {
	return []string{ShellInterp(scriptBody), "-ec", scriptBody}
}

// ElectionPreStopScript is the storage preStop demote hook (admin socket, then iproto fallback).
func ElectionPreStopScript() string {
	return mustScript("election_pre_stop.sh")
}

// withSSL prepends tt_ssl_args helper for iproto TLS jobs (shebang stays first).
func withSSL(name string) string {
	shebang, rest := takeShebang(mustScript(name))
	return shebang + scriptLib + rest
}

// withBackupSSL prepends SSL + S3 path join helpers (empty destination prefix safe).
func withBackupSSL(name string) string {
	shebang, rest := takeShebang(mustScript(name))
	return shebang + scriptLib + stripShebang(mustScript("lib_s3_path.sh")) + rest
}

// ClientUserName returns the app client username from PlatformSpec credentials (default "client").
func ClientUserName(creds sdktypes.CredentialsRuntime) string {
	if u := strings.TrimSpace(creds.ClientUser); u != "" {
		return u
	}
	return "client"
}

// ClientPasswordSecretRef returns a SecretKeySelector from PlatformSpec credentials (may be nil).
func ClientPasswordSecretRef(creds sdktypes.CredentialsRuntime) *corev1.SecretKeySelector {
	if strings.TrimSpace(creds.ClientSecretName) == "" {
		return nil
	}
	key := creds.ClientSecretKey
	return &corev1.SecretKeySelector{
		LocalObjectReference: corev1.LocalObjectReference{Name: creds.ClientSecretName},
		Key:                  key,
	}
}

// RouterURI is user:pass@host:port of the first router pod, for Jobs (backup, spaces, restore).
func RouterURI(user, pass, namespace string) string {
	host := fmt.Sprintf("%s:%d", sdknaming.RouterHost(namespace), DefaultAppPort)
	if pass == "" {
		return fmt.Sprintf("%s@%s", user, host)
	}
	return fmt.Sprintf("%s:%s@%s", user, pass, host)
}

// SpacesScript creates spaces by name/engine via router (box.schema.space.create).
// Indexes/format/grants stay in SpaceSpec for future; not applied here — TDB spaces
// for vshard/crud need a product-approved schema path, not ad-hoc Lua on the router.
func SpacesScript(spacesJSON string) string {
	escaped := strings.ReplaceAll(spacesJSON, `'`, `'\''`)
	return strings.Replace(withSSL("spaces.sh"), "__SPACES_JSON__", escaped, 1)
}

// BackupOrchestrateScript fans out per-member Jobs (one PVC each) and writes a run manifest.
func BackupOrchestrateScript() string {
	return withBackupSSL("backup_orchestrate.sh")
}

// BackupMemberScript backs up a single storage member (CSI-safe: kubectl exec, no PVC) to S3.
func BackupMemberScript() string {
	return withBackupSSL("backup_member.sh")
}

// ExtReplicationScript probes remote endpoints (host:port list via ENDPOINTS env).
func ExtReplicationScript() string {
	return mustScript("ext_replication.sh")
}

// RestoreScript restores one member PVC (runs/ layout or legacy tar.gz).
// Operator deletes storage pods before member Jobs start; recreates after all succeed.
func RestoreScript() string {
	shebang, rest := takeShebang(mustScript("restore.sh"))
	return shebang + stripShebang(mustScript("lib_s3_path.sh")) + rest
}

// RestoreCredsScript force-applies cluster Secret passwords into box after restore
// via storage-0-0 local console (kubectl exec).
func RestoreCredsScript() string {
	return mustScript("restore_creds.sh")
}
