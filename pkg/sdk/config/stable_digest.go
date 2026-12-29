package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
)

func stableCollectorDigest(sources []namedMapDigest) string {
	h := sha256.New()
	for _, src := range sources {
		_, _ = h.Write([]byte(src.name))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write(stableJSONBytes(src.data))
		_, _ = h.Write([]byte{0})
	}
	sum := h.Sum(nil)
	return "goconf:" + hex.EncodeToString(sum[:16])
}

type namedMapDigest struct {
	name string
	data map[string]any
}

func stableJSONBytes(v any) []byte {
	sorted := sortJSONValue(v)
	buf, err := json.Marshal(sorted)
	if err != nil {
		return []byte(fmtFallback(v))
	}
	return buf
}

func sortJSONValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			out[k] = sortJSONValue(t[k])
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = sortJSONValue(item)
		}
		return out
	default:
		return v
	}
}

func fmtFallback(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return buf.String()
}
