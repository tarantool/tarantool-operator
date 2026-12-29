package config

import (
	"fmt"

	"tarantool-operator/pkg/sdk/workload/meta"
)

// metricsExportCfg is roles_cfg for roles.metrics-export (typed, not string snippets).
type metricsExportCfg struct {
	HTTP []metricsExportHTTP `yaml:"http"`
}

type metricsExportHTTP struct {
	Listen    string                  `yaml:"listen"`
	Endpoints []metricsExportEndpoint `yaml:"endpoints"`
}

type metricsExportEndpoint struct {
	Path   string `yaml:"path"`
	Format string `yaml:"format"`
}

// MetricsExportRolesCfg is the shared roles_cfg snippet for roles.metrics-export.
func MetricsExportRolesCfg() map[string]any {
	return map[string]any{
		"roles.metrics-export": metricsExportCfg{
			HTTP: []metricsExportHTTP{{
				Listen: fmt.Sprintf("0.0.0.0:%d", meta.DefaultMetricsPort),
				Endpoints: []metricsExportEndpoint{
					{Path: "/metrics", Format: "prometheus"},
				},
			}},
		},
	}
}
