package config

import (
	"fmt"
	"sort"
	"strconv"
	"unicode"

	sdknaming "tarantool-operator/pkg/sdk/naming"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

// Prefixes of the replicaset names the operator generates in the config.
const (
	replicasetPrefixRouter  = "replicaset-router"
	replicasetPrefixStorage = "replicaset-storage"
)

// operatorGroupPrefix maps a group the operator owns to the prefix of its
// config replicaset names. Other groups, such as external replication peers,
// keep the names the user wrote.
var operatorGroupPrefix = map[string]string{
	sdktypes.GroupRouters:  replicasetPrefixRouter,
	sdktypes.GroupStorages: replicasetPrefixStorage,
}

// mapDeclaredTopology renames the replicasets and instances a user declares in
// config.groups to the names the operator gives its workloads. The operator
// names replicaset objects routers-001 and pods routers-001-0, and starts each
// pod with that instance name, so a config under any other name would never
// match. Declared entries map by position in natural order, which also keeps
// their per-instance settings and the replicaset leader.
func mapDeclaredTopology(groups map[string]any) {
	for group, prefix := range operatorGroupPrefix {
		g, ok := groups[group].(map[string]any)
		if !ok {
			continue
		}
		declared, ok := g[yamlKeyReplicasets].(map[string]any)
		if !ok || len(declared) == 0 {
			continue
		}
		names := make([]string, 0, len(declared))
		for name := range declared {
			names = append(names, name)
		}
		sortNatural(names)
		mapped := make(map[string]any, len(declared))
		for i, name := range names {
			rs, _ := declared[name].(map[string]any)
			mapped[fmt.Sprintf("%s-%d", prefix, i)] = mapDeclaredReplicaset(group, i+1, rs)
		}
		g[yamlKeyReplicasets] = mapped
	}
}

func mapDeclaredReplicaset(group string, index int, rs map[string]any) map[string]any {
	if rs == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(rs))
	for k, v := range rs {
		out[k] = v
	}
	declared, ok := rs[yamlKeyInstances].(map[string]any)
	if !ok {
		return out
	}
	names := make([]string, 0, len(declared))
	for name := range declared {
		names = append(names, name)
	}
	sortNatural(names)
	rsK8s := sdknaming.ReplicasetName(group, index)
	insts := make(map[string]any, len(declared))
	newName := make(map[string]string, len(declared))
	for i, name := range names {
		newName[name] = sdknaming.InstanceName(rsK8s, i)
		insts[newName[name]] = declared[name]
	}
	out[yamlKeyInstances] = insts
	if leader, ok := rs["leader"].(string); ok {
		if mapped, ok := newName[leader]; ok {
			out["leader"] = mapped
		}
	}
	return out
}

// sortNatural orders names so that a run of digits compares as a number:
// storage-2 sorts before storage-10.
func sortNatural(names []string) {
	sort.SliceStable(names, func(i, j int) bool { return naturalLess(names[i], names[j]) })
}

func naturalLess(a, b string) bool {
	for a != "" && b != "" {
		ad, bd := unicode.IsDigit(rune(a[0])), unicode.IsDigit(rune(b[0]))
		if ad && bd {
			an, ar := splitDigits(a)
			bn, br := splitDigits(b)
			ai, _ := strconv.ParseUint(an, 10, 64)
			bi, _ := strconv.ParseUint(bn, 10, 64)
			if ai != bi {
				return ai < bi
			}
			a, b = ar, br
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func splitDigits(s string) (string, string) {
	i := 0
	for i < len(s) && unicode.IsDigit(rune(s[i])) {
		i++
	}
	return s[:i], s[i:]
}
