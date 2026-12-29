package config

// asMap returns v as map[string]any.
func asMap(v any) (map[string]any, bool) {
	m, ok := v.(map[string]any)
	return m, ok
}

// ensureMap returns parent[key], creating an empty map when missing.
func ensureMap(parent map[string]any, key string) map[string]any {
	if parent == nil {
		parent = map[string]any{}
	}
	if cur, ok := asMap(parent[key]); ok {
		return cur
	}
	cur := map[string]any{}
	parent[key] = cur
	return cur
}
