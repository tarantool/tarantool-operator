package config

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/tarantool/go-config/v2/tarantool"
)

// SchemaVersionForImageTag maps a container image tag to an embedded Tarantool JSON Schema version.
// Empty or "latest" uses the newest embedded schema; unknown tags fall back to the greatest
// embedded version not newer than the tag, then newest.
func SchemaVersionForImageTag(imageTag string) string {
	versions := tarantool.SchemaVersions()
	if len(versions) == 0 {
		return ""
	}
	tag := normalizeImageTag(imageTag)
	if tag == "" || strings.EqualFold(tag, "latest") {
		return versions[len(versions)-1]
	}
	if _, err := tarantool.Schema(tag); err == nil {
		return tag
	}
	best := ""
	for _, v := range versions {
		if semverLTE(v, tag) {
			best = v
		}
	}
	if best != "" {
		return best
	}
	return versions[len(versions)-1]
}

func normalizeImageTag(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if i := strings.LastIndex(raw, ":"); i >= 0 {
		raw = raw[i+1:]
	}
	if i := strings.IndexAny(raw, "-_"); i >= 0 {
		prefix := raw[:i]
		if _, err := tarantool.Schema(prefix); err == nil {
			return prefix
		}
		if _, err := parseSemver(prefix); err == nil {
			return prefix
		}
	}
	return raw
}

func semverLTE(a, b string) bool {
	return compareSemver(a, b) <= 0
}

func compareSemver(a, b string) int {
	aParts, aErr := parseSemver(a)
	bParts, bErr := parseSemver(b)
	switch {
	case aErr != nil && bErr != nil:
		return strings.Compare(a, b)
	case aErr != nil:
		return 1
	case bErr != nil:
		return -1
	}
	for i := range 3 {
		if aParts[i] != bParts[i] {
			return aParts[i] - bParts[i]
		}
	}
	return 0
}

func parseSemver(v string) ([3]int, error) {
	parts := strings.SplitN(v, ".", 4)
	if len(parts) != 3 {
		return [3]int{}, fmt.Errorf("invalid semver %q", v)
	}
	var out [3]int
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return [3]int{}, fmt.Errorf("invalid semver segment %q in %q: %w", p, v, err)
		}
		out[i] = n
	}
	return out, nil
}
