// Package vshard drives vshard router operations via iproto (replaces tt Jobs).
package vshard

import (
	"context"
	"fmt"
	"strings"
	"time"

	"tarantool-operator/pkg/sdk/iproto"
)

const (
	defaultAttempts = 30
	defaultSleep    = 10 * time.Second
)

// ConnectParams is router dial configuration.
type ConnectParams struct {
	Address  string
	User     string
	Password string
	TLS      *iproto.TLSConfig
}

// Connect dials a Tarantool router instance.
func Connect(ctx context.Context, p ConnectParams) (*iproto.Client, error) {
	addr := strings.TrimSpace(p.Address)
	if addr == "" {
		return nil, fmt.Errorf("vshard: address required")
	}
	cfg := iproto.Config{Address: addr, User: p.User, Password: p.Password}
	if p.TLS != nil && p.TLS.Enabled {
		cfg.TLS = p.TLS
	}
	cli, err := iproto.Connect(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("vshard connect router: %w", err)
	}
	return cli, nil
}

// WaitRouterRunning polls box.info.status until running or attempts exhausted.
func WaitRouterRunning(ctx context.Context, cli *iproto.Client) error {
	var lastErr error
	for i := 0; i < defaultAttempts; i++ {
		status, err := cli.BoxStatus(ctx)
		if err == nil && strings.EqualFold(status, "running") {
			return nil
		}
		if err != nil {
			lastErr = err
		} else {
			lastErr = fmt.Errorf("router status %q", status)
		}
		if i+1 < defaultAttempts {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(defaultSleep):
			}
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("router not ready")
	}
	return lastErr
}

// Bootstrap runs vshard.router.bootstrap on the router (idempotent).
func Bootstrap(ctx context.Context, cli *iproto.Client) error {
	if cli == nil {
		return fmt.Errorf("vshard: client required")
	}
	const lua = `
local ok, err = pcall(function()
  return require('vshard').router.bootstrap({if_not_bootstrapped = true})
end)
if ok then return true end
local msg = tostring(err)
if string.find(string.lower(msg), 'already bootstrapped') then
  return true
end
return false, msg
`
	raw, err := cli.Eval(ctx, lua)
	if err != nil {
		return err
	}
	switch v := raw.(type) {
	case bool:
		if v {
			return nil
		}
		return fmt.Errorf("vshard bootstrap returned false")
	case []any:
		if len(v) == 0 {
			return fmt.Errorf("vshard bootstrap: empty response")
		}
		if b, ok := v[0].(bool); ok && b {
			return nil
		}
		if len(v) > 1 {
			return fmt.Errorf("vshard bootstrap: %v", v[1])
		}
		return fmt.Errorf("vshard bootstrap: %v", v[0])
	default:
		return fmt.Errorf("vshard bootstrap: unexpected response %T", raw)
	}
}

// WaitRouterActive waits until vshard.router.info reports an active status.
func WaitRouterActive(ctx context.Context, cli *iproto.Client) error {
	const lua = `local ok, info = pcall(function() return require('vshard').router.info() end)
if not ok then return 'unknown' end
return info.status or 'unknown'
`
	var last string
	for i := 0; i < defaultAttempts; i++ {
		raw, err := cli.Eval(ctx, lua)
		if err == nil {
			last = routerStatusFromEval(raw)
			if routerStatusActive(last) {
				return nil
			}
		}
		if i+1 < defaultAttempts {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(defaultSleep):
			}
		}
	}
	return fmt.Errorf("vshard router not active (last status %q)", last)
}

// Rebalance bootstraps vshard and waits for router active status (topology transitions).
func Rebalance(ctx context.Context, cli *iproto.Client) error {
	if err := WaitRouterRunning(ctx, cli); err != nil {
		return err
	}
	if err := Bootstrap(ctx, cli); err != nil {
		return err
	}
	return WaitRouterActive(ctx, cli)
}

func routerStatusActive(status string) bool {
	s := strings.ToLower(strings.TrimSpace(status))
	switch s {
	case statusGreen, statusYellow, "active", "ok", statusUnknown:
		return true
	default:
		return s != "" && strings.ContainsAny(s, "0123456789")
	}
}

// routerStatusFromEval turns the eval result into a status name. vshard
// reports router.info().status as a number: 0 green, 1 yellow, 2 orange, 3 red.
const (
	statusGreen   = "green"
	statusUnknown = "unknown"
	statusYellow  = "yellow"
)

func routerStatusFromEval(raw any) string {
	switch v := raw.(type) {
	case []any:
		if len(v) == 0 {
			return statusUnknown
		}
		return routerStatusFromEval(v[0])
	case string:
		return v
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		return routerStatusName(fmt.Sprint(v))
	default:
		return statusUnknown
	}
}

func routerStatusName(n string) string {
	switch n {
	case "0":
		return statusGreen
	case "1":
		return statusYellow
	case "2":
		return "orange"
	case "3":
		return "red"
	default:
		return statusUnknown
	}
}
