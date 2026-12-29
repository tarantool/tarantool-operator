package placement

import (
	"fmt"
	"sort"
	"strings"

	corev1 "k8s.io/api/core/v1"

	sdktypes "tarantool-operator/pkg/sdk/types"
)

// Role names match cntdb labels (storage/router).
const (
	RoleStorage = "storage"
	RoleRouter  = "router"
)

// ForRole returns role-specific placement, falling back to global Placement.
func ForRole(plat sdktypes.PlatformSpec, role string) (map[string]string, []corev1.Toleration, *corev1.Affinity) {
	var rolePlat sdktypes.PlacementSpec
	switch role {
	case RoleRouter:
		rolePlat = plat.Router.Placement
	case RoleStorage:
		rolePlat = plat.Storage.Placement
	}
	if hasPlacement(rolePlat) {
		return rolePlat.NodeSelector, rolePlat.Tolerations, rolePlat.Affinity
	}
	g := plat.Placement
	if !hasPlacement(g) {
		return nil, nil, nil
	}
	return g.NodeSelector, g.Tolerations, g.Affinity
}

func hasPlacement(p sdktypes.PlacementSpec) bool {
	return len(p.NodeSelector) > 0 || len(p.Tolerations) > 0 || p.Affinity != nil
}

// Apply sets nodeSelector/tolerations/affinity on the PodSpec for the role.
func Apply(spec *corev1.PodSpec, plat sdktypes.PlatformSpec, role string) {
	ns, tol, aff := ForRole(plat, role)
	if len(ns) > 0 {
		spec.NodeSelector = ns
	}
	if len(tol) > 0 {
		spec.Tolerations = normalizeTolerations(tol)
	}
	if aff != nil {
		spec.Affinity = aff
	}
}

// normalizeTolerations fixes chart typos: K8s accepts only Equal|Exists (case-sensitive).
func normalizeTolerations(in []corev1.Toleration) []corev1.Toleration {
	out := make([]corev1.Toleration, len(in))
	copy(out, in)
	for i := range out {
		switch strings.ToLower(string(out[i].Operator)) {
		case "equal", "":
			out[i].Operator = corev1.TolerationOpEqual
		case "exists":
			out[i].Operator = corev1.TolerationOpExists
		}
	}
	return out
}

// ApplyOpsJob applies storage placement with global fallback.
// Ops Jobs (backup/restore/bootstrap/…) often mount storage PVCs and should
// land where storage (or the shared tarantool pool) runs.
func ApplyOpsJob(spec *corev1.PodSpec, plat sdktypes.PlatformSpec) {
	Apply(spec, plat, RoleStorage)
}

// OpsJobSchedYAML returns nodeSelector + tolerations YAML indented for nesting
// under a Job Pod template.spec (6 spaces). Used by backup_orchestrate.sh when
// kubectl-creating member Jobs (Go ApplyOpsJob cannot reach those Pods).
// Affinity is omitted: backup member Jobs are CSI-safe (no PVC co-location).
func OpsJobSchedYAML(plat sdktypes.PlatformSpec) string {
	ns, tol, _ := ForRole(plat, RoleStorage)
	tol = normalizeTolerations(tol)
	if len(ns) == 0 && len(tol) == 0 {
		return ""
	}
	var b strings.Builder
	if len(ns) > 0 {
		keys := make([]string, 0, len(ns))
		for k := range ns {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		b.WriteString("      nodeSelector:\n")
		for _, k := range keys {
			fmt.Fprintf(&b, "        %s: %q\n", k, ns[k])
		}
	}
	if len(tol) > 0 {
		b.WriteString("      tolerations:\n")
		for _, t := range tol {
			op := string(t.Operator)
			if op == "" {
				op = string(corev1.TolerationOpEqual)
			}
			b.WriteString("        - key: " + yamlQuote(t.Key) + "\n")
			b.WriteString("          operator: " + yamlQuote(op) + "\n")
			if t.Value != "" {
				b.WriteString("          value: " + yamlQuote(t.Value) + "\n")
			}
			if t.Effect != "" {
				b.WriteString("          effect: " + yamlQuote(string(t.Effect)) + "\n")
			}
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func yamlQuote(s string) string {
	return fmt.Sprintf("%q", s)
}
