package config

import (
	"encoding/hex"
	"strings"
	"testing"
)

func FuzzStableCollectorDigest(f *testing.F) {
	f.Add("global", "a", "1", "b", "2")
	f.Add("", "", "", "", "")
	f.Add("groups", "k", "v", "k", "w")
	f.Add("x\x00y", "\xff", "\x00", "z", "{}")

	f.Fuzz(func(t *testing.T, name, k1, v1, k2, v2 string) {
		if k1 == k2 {
			t.Skip("duplicate keys make the map order-dependent")
		}
		a := []namedMapDigest{{name: name, data: map[string]any{k1: v1, k2: v2}}}
		b := []namedMapDigest{{name: name, data: map[string]any{k2: v2, k1: v1}}}
		d1, d2 := stableCollectorDigest(a), stableCollectorDigest(b)
		if d1 != d2 {
			t.Fatalf("digest depends on map order: %q vs %q", d1, d2)
		}
		if stableCollectorDigest(a) != d1 {
			t.Fatal("digest not stable across calls")
		}
		hexPart, ok := strings.CutPrefix(d1, "goconf:")
		if !ok || len(hexPart) != 32 {
			t.Fatalf("unexpected digest shape %q", d1)
		}
		if _, err := hex.DecodeString(hexPart); err != nil {
			t.Fatalf("not valid hex: %v", err)
		}
	})
}
