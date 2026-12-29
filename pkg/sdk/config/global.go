package config

import (
	"strconv"
	"strings"

	"tarantool-operator/pkg/sdk/cluster"
)

var globalKnobKeys = []string{"log", yamlKeyMemtx, "wal", yamlKeySharding, yamlKeySnapshot, yamlKeyReplication}

// DefaultGlobalKnobs is the baseline Tarantool 3 config fragment (log, memtx, wal, vshard).
func DefaultGlobalKnobs() map[string]any {
	return map[string]any{
		"log": map[string]any{
			"level": "info",
		},
		yamlKeyMemtx: map[string]any{
			"memory": int64(256 * 1024 * 1024),
		},
		yamlKeySharding: map[string]any{
			"bucket_count": 30000,
		},
		yamlKeySnapshot: map[string]any{
			"count": 2,
			"by": map[string]any{
				"interval": 3600,
			},
		},
		"wal": map[string]any{
			"mode": yamlKeyWalModeWrite,
		},
		yamlKeyReplication: map[string]any{
			"timeout": 1,
		},
	}
}

// mergedGlobalKnobs returns the fully merged global config fragment (go-config collectors).
func mergedGlobalKnobs(h *cluster.Handle) map[string]any {
	if h == nil {
		return DefaultGlobalKnobs()
	}
	src, err := configCollectors(h, h.Hooks)
	if err != nil {
		return DefaultGlobalKnobs()
	}
	if len(src) == 0 {
		return DefaultGlobalKnobs()
	}
	merged := mergeCollectorSources(src)
	out := deepMergeMaps(nil, DefaultGlobalKnobs())
	for _, k := range globalKnobKeys {
		if v, ok := merged[k]; ok {
			out[k] = v
		}
	}
	return out
}

func deepMergeMaps(dst, src map[string]any) map[string]any {
	if len(src) == 0 {
		if dst == nil {
			return map[string]any{}
		}
		return dst
	}
	if dst == nil {
		dst = map[string]any{}
	}
	for k, v := range src {
		if sm, ok := v.(map[string]any); ok {
			var dm map[string]any
			if cur, ok := dst[k].(map[string]any); ok {
				dm = cur
			}
			dst[k] = deepMergeMaps(dm, sm)
			continue
		}
		dst[k] = v
	}
	return dst
}

// globalRestartKnobs holds memtx/wal values for config-restart gates.
type globalRestartKnobs struct {
	LogLevel           string
	MemtxMemoryBytes   int64
	BucketCount        int
	CheckpointInterval int
	CheckpointCount    int
	WalMode            string
	ReplicationTimeout *int
}

func globalRestartKnobsFromConfig(h *cluster.Handle) globalRestartKnobs {
	return appFromGlobal(mergedGlobalKnobs(h))
}

func appFromGlobal(g map[string]any) globalRestartKnobs {
	out := globalRestartKnobs{
		LogLevel:           "info",
		MemtxMemoryBytes:   256 * 1024 * 1024,
		BucketCount:        30000,
		CheckpointInterval: 3600,
		CheckpointCount:    2,
		WalMode:            yamlKeyWalModeWrite,
	}
	if g == nil {
		return out
	}
	if v := globalString(g, "log", "level"); v != "" {
		out.LogLevel = v
	}
	if v := globalInt64(g, "memtx", "memory"); v > 0 {
		out.MemtxMemoryBytes = v
	}
	if v := globalInt(g, yamlKeySharding, "bucket_count"); v > 0 {
		out.BucketCount = v
	}
	if snap, ok := asMap(g[yamlKeySnapshot]); ok {
		if v := globalInt(snap, "count"); v > 0 {
			out.CheckpointCount = v
		}
		if by, ok := asMap(snap["by"]); ok {
			if v := globalInt(by, "interval"); v > 0 {
				out.CheckpointInterval = v
			}
		}
	}
	if v := globalString(g, "wal", "mode"); v != "" {
		out.WalMode = v
	}
	if rep, ok := asMap(g[yamlKeyReplication]); ok {
		if v, ok := globalIntOptional(rep, "timeout"); ok {
			out.ReplicationTimeout = &v
		}
	}
	return out
}

func globalString(g map[string]any, keys ...string) string {
	v := globalValue(g, keys...)
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func globalInt(g map[string]any, keys ...string) int {
	v, ok := globalIntOptional(g, keys...)
	if !ok {
		return 0
	}
	return v
}

func globalInt64(g map[string]any, keys ...string) int64 {
	v := globalValue(g, keys...)
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	case string:
		i, err := strconv.ParseInt(strings.TrimSpace(n), 10, 64)
		if err != nil {
			return 0
		}
		return i
	default:
		return 0
	}
}

func globalIntOptional(g map[string]any, keys ...string) (int, bool) {
	v := globalValue(g, keys...)
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	default:
		return 0, false
	}
}

func globalValue(g map[string]any, keys ...string) any {
	cur := any(g)
	for _, key := range keys {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = m[key]
	}
	return cur
}
