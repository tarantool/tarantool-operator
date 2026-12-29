// Package iproto wraps go-tarantool for operator→instance cluster ops (ADR L8).
package iproto

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tarantool/go-tarantool/v3"
	tlsdialer "github.com/tarantool/go-tlsdialer/v2"
	"github.com/tarantool/go-tlsdialer/v2/backend/gostls"
)

const defaultDialTimeout = 10 * time.Second

// Config is connection parameters for one Tarantool instance.
type Config struct {
	Address  string
	User     string
	Password string
	TLS      *TLSConfig
}

// Client is a single iproto connection to one instance.
type Client struct {
	conn *tarantool.Connection
}

// Connect dials a Tarantool instance (plain TCP or TLS via go-tlsdialer).
func Connect(ctx context.Context, cfg Config) (*Client, error) {
	addr := strings.TrimSpace(cfg.Address)
	if addr == "" {
		return nil, fmt.Errorf("iproto: address required")
	}
	if !strings.Contains(addr, "://") {
		addr = "tcp://" + addr
	}
	dctx, cancel := context.WithTimeout(ctx, defaultDialTimeout)
	defer cancel()

	var dialer tarantool.Dialer
	if cfg.TLS != nil && cfg.TLS.Enabled {
		dialer = tlsdialer.TLSDialer{
			Address:     addr,
			User:        cfg.User,
			Password:    cfg.Password,
			SslCaFile:   cfg.TLS.CaFile,
			SslCertFile: cfg.TLS.CertFile,
			SslKeyFile:  cfg.TLS.KeyFile,
			Backend:     gostls.New(),
		}
	} else {
		dialer = tarantool.NetDialer{
			Address:  addr,
			User:     cfg.User,
			Password: cfg.Password,
		}
	}
	conn, err := tarantool.Connect(dctx, dialer, tarantool.Opts{})
	if err != nil {
		return nil, fmt.Errorf("iproto connect %s: %w", cfg.Address, err)
	}
	return &Client{conn: conn}, nil
}

// Close closes the connection.
func (c *Client) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

// BoxReadOnly returns box.info.ro (true = read-only replica).
func (c *Client) BoxReadOnly(ctx context.Context) (bool, error) {
	if c == nil || c.conn == nil {
		return false, fmt.Errorf("iproto: not connected")
	}
	raw, err := c.conn.Do(tarantool.NewEvalRequest("return box.info.ro").Context(ctx)).Get()
	if err != nil {
		return false, err
	}
	return evalBool(raw)
}

// BoxStatus returns box.info.status (ready when "running").
func (c *Client) BoxStatus(ctx context.Context) (string, error) {
	if c == nil || c.conn == nil {
		return "", fmt.Errorf("iproto: not connected")
	}
	raw, err := c.conn.Do(tarantool.NewEvalRequest("return box.info.status").Context(ctx)).Get()
	if err != nil {
		return "", err
	}
	return evalString(raw)
}

// BoxHealthy reports whether the instance passes box.info health (RFC liveness).
// Prefers box.info.health when present; falls back to box.info.status == "running".
func (c *Client) BoxHealthy(ctx context.Context) (bool, error) {
	if c == nil || c.conn == nil {
		return false, fmt.Errorf("iproto: not connected")
	}
	const lua = `
local function ok_status(s)
  if s == nil then return false end
  s = string.lower(tostring(s))
  return s == 'running' or s == 'green' or s == 'healthy' or s == 'ok'
end
if box.info.health ~= nil then
  local h = box.info.health
  if type(h) == 'boolean' then return h end
  if type(h) == 'table' then
    if h.status ~= nil then return ok_status(h.status) end
    if h.healthy ~= nil then return h.healthy end
  end
end
return ok_status(box.info.status)
`
	raw, err := c.conn.Do(tarantool.NewEvalRequest(lua).Context(ctx)).Get()
	if err != nil {
		return false, err
	}
	return evalBool(raw)
}

func evalString(raw any) (string, error) {
	switch v := raw.(type) {
	case string:
		return v, nil
	case []any:
		if len(v) == 0 {
			return "", fmt.Errorf("iproto: empty eval response")
		}
		return evalString(v[0])
	default:
		return "", fmt.Errorf("iproto: unexpected eval type %T", raw)
	}
}

// Eval runs arbitrary Lua on the instance.
func (c *Client) Eval(ctx context.Context, lua string) (any, error) {
	if c == nil || c.conn == nil {
		return nil, fmt.Errorf("iproto: not connected")
	}
	return c.conn.Do(tarantool.NewEvalRequest(lua).Context(ctx)).Get()
}

// Demote calls box.ctl.demote() on the instance (election graceful step-down).
func (c *Client) Demote(ctx context.Context) error {
	if c == nil || c.conn == nil {
		return fmt.Errorf("iproto: not connected")
	}
	_, err := c.conn.Do(tarantool.NewEvalRequest("return box.ctl.demote()").Context(ctx)).Get()
	return err
}

// SchemaUpgrade runs box.schema.upgrade() once on the instance leader.
func (c *Client) SchemaUpgrade(ctx context.Context) error {
	if c == nil || c.conn == nil {
		return fmt.Errorf("iproto: not connected")
	}
	_, err := c.conn.Do(tarantool.NewEvalRequest("return box.schema.upgrade()").Context(ctx)).Get()
	return err
}

// ReloadConfig calls require('config'):reload() on the instance (file mode dynamic keys).
func (c *Client) ReloadConfig(ctx context.Context) error {
	if c == nil || c.conn == nil {
		return fmt.Errorf("iproto: not connected")
	}
	_, err := c.conn.Do(tarantool.NewEvalRequest(`return require('config'):reload()`).Context(ctx)).Get()
	return err
}

func evalBool(raw any) (bool, error) {
	switch v := raw.(type) {
	case bool:
		return v, nil
	case []any:
		if len(v) == 0 {
			return false, fmt.Errorf("iproto: empty eval response")
		}
		return evalBool(v[0])
	default:
		return false, fmt.Errorf("iproto: unexpected eval type %T", raw)
	}
}
