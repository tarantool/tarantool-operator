package config

import (
	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/tt"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

func instanceDocMap(uri string, ssl bool) map[string]any {
	listen := map[string]any{"uri": uri}
	advertise := map[string]any{yamlKeyClient: uri}
	if ssl {
		listen["params"] = map[string]any{yamlKeyTransport: "ssl"}
		// The listener speaks TLS only, so replication (peer) and vshard
		// (sharding) must dial TLS too. Tarantool rejects params without an
		// uri, so each instance advertises its own address next to them.
		for _, who := range []string{"peer", yamlKeySharding} {
			advertise[who] = map[string]any{
				"uri": uri,
				"params": map[string]any{
					yamlKeyTransport: "ssl",
					"ssl_ca_file":    tlsCAPath,
				},
			}
		}
	}
	return map[string]any{
		yamlKeyIproto: map[string]any{
			"listen":         []any{listen},
			yamlKeyAdvertise: advertise,
		},
	}
}

// InstanceDocMap builds one instance block (exported for product augmenters).
func InstanceDocMap(uri string, ssl bool) map[string]any {
	return instanceDocMap(uri, ssl)
}

func configContextMap(h *cluster.Handle) map[string]any {
	clientUser := tt.ClientUserName(h.Plat.Credentials)
	ctx := map[string]any{
		"client_password": map[string]any{"from": "env", "env": envClientCred},
		"admin_password":  map[string]any{"from": "env", "env": envAdminCred},
	}
	for _, u := range h.Plat.Credentials.ExtraUsers {
		if skipExtraCredUser(u.Name, clientUser) {
			continue
		}
		ctx["extra_user_"+u.Name+"_password"] = map[string]any{
			"from": "env",
			"env":  extraUserCredEnv(u.Name),
		}
	}
	return ctx
}

func credentialUsersMap(h *cluster.Handle, clientUser string) map[string]any {
	users := map[string]any{
		clientUser: map[string]any{
			yamlKeyPassword: yamlClientPasswordTpl,
			yamlKeyRoles:    []any{roleSuper},
		},
		tarantoolAdminUser: map[string]any{
			yamlKeyPassword: yamlAdminPasswordTpl,
			yamlKeyRoles:    []any{roleSuper, yamlKeySharding, yamlKeyReplication},
		},
	}
	for _, u := range h.Plat.Credentials.ExtraUsers {
		if skipExtraCredUser(u.Name, clientUser) {
			continue
		}
		cu := map[string]any{
			yamlKeyPassword: extraUserPasswordTpl(u.Name),
			yamlKeyRoles:    toAnySlice(u.Roles),
		}
		if len(u.Privileges) > 0 {
			privs := make([]any, 0, len(u.Privileges))
			for _, p := range u.Privileges {
				pm := map[string]any{}
				if len(p.Permissions) > 0 {
					pm["permissions"] = toAnySlice(p.Permissions)
				}
				if p.Universe != nil {
					pm["universe"] = *p.Universe
				}
				if len(p.Spaces) > 0 {
					pm["spaces"] = toAnySlice(p.Spaces)
				}
				privs = append(privs, pm)
			}
			cu["privileges"] = privs
		}
		users[u.Name] = cu
	}
	return users
}

func toAnySlice(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

func applyShardingMap(g map[string]any, roles []string) {
	if len(roles) == 0 {
		delete(g, yamlKeySharding)
		return
	}
	g[yamlKeySharding] = map[string]any{yamlKeyRoles: toAnySlice(roles)}
}

func bootstrapStrategy(h *cluster.Handle) string {
	if h != nil && h.Config.BootstrapStrategy != "" {
		return h.Config.BootstrapStrategy
	}
	return "auto"
}

const (
	failoverElection   = "election"
	failoverManual     = "manual"
	failoverSupervised = "supervised"
)

func replicationFailover(h *cluster.Handle) string {
	if h == nil {
		return failoverElection
	}
	switch h.Config.Failover {
	case sdktypes.FailoverManual:
		return failoverManual
	case sdktypes.FailoverSupervised:
		return failoverSupervised
	case sdktypes.FailoverElection:
		return failoverElection
	}
	return failoverElection
}
