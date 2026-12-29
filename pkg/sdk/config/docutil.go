package config

// TLSEnabledFromDoc reports whether iproto.ssl is set in a config document map.
func TLSEnabledFromDoc(doc map[string]any) bool {
	iproto, _ := doc["iproto"].(map[string]any)
	if iproto == nil {
		return false
	}
	_, ok := iproto["ssl"]
	return ok
}
