// Command instance-manager is a PID1 wrapper for Tarantool app pods:
// supervises the child (restart on crash), serves HTTP probes, and reports RW/RO role.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"tarantool-operator/pkg/sdk/iproto"
)

const (
	rolePrimary          = "primary"
	roleReplica          = "replica"
	roleUnknown          = "unknown"
	roleSource           = "iproto"
	defaultTarantoolUser = "admin"
)

type roleView struct {
	Role   string `json:"role"`
	RO     *bool  `json:"ro,omitempty"`
	Err    string `json:"error,omitempty"`
	At     string `json:"observedAt,omitempty"`
	Source string `json:"source,omitempty"`
}

type roleState struct {
	mu sync.RWMutex
	roleView
}

func (s *roleState) snapshot() roleView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.roleView
}

func (s *roleState) set(role string, ro *bool, errMsg, source string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Role = role
	s.RO = ro
	s.Err = errMsg
	s.Source = source
	s.At = time.Now().UTC().Format(time.RFC3339)
}

type childState struct {
	mu        sync.RWMutex
	alive     bool
	pid       int
	restarts  int
	lastExit  string
	lastStart string
}

func (c *childState) snapshot() map[string]any {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return map[string]any{
		"alive":     c.alive,
		"pid":       c.pid,
		"restarts":  c.restarts,
		"lastExit":  c.lastExit,
		"lastStart": c.lastStart,
	}
}

func (c *childState) started(pid int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.alive = true
	c.pid = pid
	c.lastStart = time.Now().UTC().Format(time.RFC3339)
}

func (c *childState) exited(err error, restarted bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.alive = false
	c.pid = 0
	if err != nil {
		c.lastExit = err.Error()
	} else {
		c.lastExit = "exit 0"
	}
	if restarted {
		c.restarts++
	}
}

func main() {
	probeAddr := flag.String("probe-addr", ":8083", "HTTP probe listen address")
	iprotoAddr := flag.String("iproto-addr", "auto", "TCP address for readiness (host:port). \"auto\" uses POD_IP:3301, or {TT_INSTANCE_NAME}.{headless}:3301 when TLS is mounted")
	roleEvery := flag.Duration("role-interval", 5*time.Second, "how often to refresh box.info.ro role")
	restartBackoff := flag.Duration("restart-backoff", 2*time.Second, "initial backoff before restarting a crashed child")
	restartBackoffMax := flag.Duration("restart-backoff-max", 30*time.Second, "max backoff between child restarts")
	flag.Parse()
	childArgs := flag.Args()
	if len(childArgs) == 0 {
		fmt.Fprintln(os.Stderr, "usage: tarantool-im [flags] -- <tarantool command...>")
		os.Exit(2)
	}

	dialAddr := resolveIprotoAddr(*iprotoAddr)
	state := &roleState{}
	state.set(roleUnknown, nil, "", "")
	child := &childState{}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)

	go pollRole(ctx, state, *iprotoAddr, *roleEvery)

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if !child.aliveSnapshot() {
			http.Error(w, "child not running", http.StatusServiceUnavailable)
			return
		}
		healthy, err := probeBoxHealth(r.Context(), resolveIprotoAddr(*iprotoAddr))
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		if !healthy {
			http.Error(w, "box not healthy", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		writeProbeBody(w, "ok")
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if !child.aliveSnapshot() {
			http.Error(w, "child not running", http.StatusServiceUnavailable)
			return
		}
		status, err := probeBoxStatus(r.Context(), resolveIprotoAddr(*iprotoAddr))
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		if !strings.EqualFold(status, "running") {
			http.Error(w, "box.info.status="+status, http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		writeProbeBody(w, "ready")
	})
	mux.HandleFunc("/role", func(w http.ResponseWriter, _ *http.Request) {
		snap := state.snapshot()
		w.Header().Set("Content-Type", "application/json")
		if snap.Role == roleUnknown && snap.Err != "" {
			w.WriteHeader(http.StatusServiceUnavailable)
		} else {
			w.WriteHeader(http.StatusOK)
		}
		encodeProbeJSON(w, snap)
	})
	mux.HandleFunc("/status", func(w http.ResponseWriter, _ *http.Request) {
		snap := state.snapshot()
		out := map[string]any{
			"iproto":  resolveIprotoAddr(*iprotoAddr),
			"role":    snap,
			"child":   child.snapshot(),
			"command": childArgs,
			"ready":   child.aliveSnapshot() && snap.Role != roleUnknown,
			"version": "tarantool-im",
		}
		w.Header().Set("Content-Type", "application/json")
		encodeProbeJSON(w, out)
	})
	srv := &http.Server{Addr: *probeAddr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Fprintf(os.Stderr, "probe server: %v\n", err)
		}
	}()

	fmt.Fprintf(os.Stderr, "tarantool-im: supervising %v (readyz→%s role-interval=%s)\n", childArgs, dialAddr, *roleEvery)

	code := superviseChild(ctx, child, childArgs, *restartBackoff, *restartBackoffMax)
	if err := srv.Shutdown(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "probe shutdown: %v\n", err)
	}
	stop()
	os.Exit(code)
}

func writeProbeBody(w http.ResponseWriter, body string) {
	if _, err := w.Write([]byte(body)); err != nil {
		fmt.Fprintf(os.Stderr, "probe write: %v\n", err)
	}
}

func encodeProbeJSON(w http.ResponseWriter, v any) {
	if err := json.NewEncoder(w).Encode(v); err != nil {
		fmt.Fprintf(os.Stderr, "probe encode: %v\n", err)
	}
}

func (c *childState) aliveSnapshot() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.alive
}

// superviseChild runs the app and restarts it on crash until ctx is cancelled.
func superviseChild(ctx context.Context, st *childState, childArgs []string, backoff, backoffMax time.Duration) int {
	if backoff <= 0 {
		backoff = 2 * time.Second
	}
	if backoffMax < backoff {
		backoffMax = backoff
	}
	delay := backoff
	var restarts atomic.Int32
	for {
		if ctx.Err() != nil {
			return 0
		}
		cmd, err := newSupervisedCmd(ctx, childArgs)
		if err != nil {
			fmt.Fprintf(os.Stderr, "start child: %v\n", err)
			return 1
		}
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		cmd.Stdin = os.Stdin
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		if err := cmd.Start(); err != nil {
			fmt.Fprintf(os.Stderr, "start child: %v\n", err)
			return 1
		}
		st.started(cmd.Process.Pid)
		err = cmd.Wait()
		if ctx.Err() != nil {
			st.exited(err, false)
			return 0
		}
		st.exited(err, true)
		n := restarts.Add(1)
		fmt.Fprintf(os.Stderr, "tarantool-im: child exited (%v); restart #%d in %s\n", err, n, delay)
		if !sleepInterruptible(ctx, delay) {
			return 0
		}
		delay *= 2
		if delay > backoffMax {
			delay = backoffMax
		}
	}
}

// newSupervisedCmd builds the pod app process. Binary must be an absolute path
// (operator sets container command); argv is not passed through a shell.
func newSupervisedCmd(ctx context.Context, args []string) (*exec.Cmd, error) {
	if len(args) == 0 {
		return nil, fmt.Errorf("empty child command")
	}
	bin := args[0]
	if !filepath.IsAbs(bin) {
		return nil, fmt.Errorf("child binary must be an absolute path: %q", bin)
	}
	bin = filepath.Clean(bin)
	// Intentional: PID1 must exec the container entrypoint argv from the CR.
	// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	return exec.CommandContext(ctx, bin, args[1:]...), nil
}

func pollRole(ctx context.Context, state *roleState, iprotoFlag string, every time.Duration) {
	if every <= 0 {
		every = 5 * time.Second
	}
	for {
		ro, err := probeBoxRO(ctx, resolveIprotoAddr(iprotoFlag))
		if err != nil {
			state.set(roleUnknown, nil, err.Error(), roleSource)
		} else {
			role := rolePrimary
			if ro {
				role = roleReplica
			}
			state.set(role, &ro, "", roleSource)
		}
		if !sleepInterruptible(ctx, every) {
			return
		}
	}
}

// sleepInterruptible waits d or returns false when ctx is cancelled.
// Prefer ctx.Done over the timer when both are ready (deterministic shutdown).
func sleepInterruptible(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer func() {
		if !t.Stop() {
			select {
			case <-t.C:
			default:
			}
		}
	}()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		select {
		case <-ctx.Done():
			return false
		default:
			return true
		}
	}
}

// probeBoxStatus returns box.info.status via iproto (RFC readiness).
func probeBoxStatus(ctx context.Context, dialAddr string) (string, error) {
	cli, err := dialBox(ctx, dialAddr)
	if err != nil {
		return "", err
	}
	defer func() { _ = cli.Close() }()
	status, err := cli.BoxStatus(ctx)
	if err != nil {
		return "", fmt.Errorf("box.info.status: %w", err)
	}
	return status, nil
}

// probeBoxHealth returns box.info health via iproto (RFC liveness).
func probeBoxHealth(ctx context.Context, dialAddr string) (bool, error) {
	cli, err := dialBox(ctx, dialAddr)
	if err != nil {
		return false, err
	}
	defer func() { _ = cli.Close() }()
	healthy, err := cli.BoxHealthy(ctx)
	if err != nil {
		return false, fmt.Errorf("box.info.health: %w", err)
	}
	return healthy, nil
}

func dialBox(ctx context.Context, dialAddr string) (*iproto.Client, error) {
	pass := strings.TrimSpace(os.Getenv("TT_ADMIN_CRED"))
	if pass == "" {
		return nil, fmt.Errorf("TT_ADMIN_CRED not set")
	}
	user := strings.TrimSpace(os.Getenv("TT_USER"))
	if user == "" {
		user = defaultTarantoolUser
	}
	cli, err := iproto.Connect(ctx, iproto.Config{
		Address:  dialAddr,
		User:     user,
		Password: pass,
		TLS:      iproto.PodTLSFromMount(""),
	})
	if err != nil {
		return nil, fmt.Errorf("iproto connect: %w", err)
	}
	return cli, nil
}

// probeBoxRO asks box.info.ro via go-tarantool iproto (TLS-aware when mounted).
func probeBoxRO(ctx context.Context, dialAddr string) (bool, error) {
	cli, err := dialBox(ctx, dialAddr)
	if err != nil {
		return false, err
	}
	defer func() { _ = cli.Close() }()
	ro, err := cli.BoxReadOnly(ctx)
	if err != nil {
		return false, fmt.Errorf("box.info.ro: %w", err)
	}
	return ro, nil
}

func resolveIprotoAddr(flagVal string) string {
	return resolveIprotoAddrMount(flagVal, "")
}

func resolveIprotoAddrMount(flagVal, tlsMountPath string) string {
	v := strings.TrimSpace(flagVal)
	if v == "" || strings.EqualFold(v, "auto") {
		if iproto.PodTLSFromMount(tlsMountPath) != nil {
			// Listen URI is {instance}.{headless}:3301?transport=ssl; dial the same
			// hostname so TLS SNI matches the fixture/cert-manager SAN.
			if inst := strings.TrimSpace(os.Getenv("TT_INSTANCE_NAME")); inst != "" {
				return net.JoinHostPort(inst+"."+instanceHeadlessService(inst), "3301")
			}
		}
		if ip := strings.TrimSpace(os.Getenv("POD_IP")); ip != "" {
			return net.JoinHostPort(ip, "3301")
		}
		return "127.0.0.1:3301"
	}
	return v
}

func instanceHeadlessService(instName string) string {
	if i := strings.LastIndex(instName, "-"); i > 0 {
		return instName[:i]
	}
	return instName
}
