package placement_test

import (
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"

	"tarantool-operator/pkg/sdk/placement"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

func TestForRole_storageThenGlobal(t *testing.T) {
	t.Parallel()
	plat := sdktypes.PlatformSpec{
		Placement: sdktypes.PlacementSpec{NodeSelector: map[string]string{"pool": "db"}},
		Storage: sdktypes.RolePodSpec{
			Placement: sdktypes.PlacementSpec{NodeSelector: map[string]string{"disk": "ssd"}},
		},
	}
	ns, _, _ := placement.ForRole(plat, placement.RoleStorage)
	if ns["disk"] != "ssd" {
		t.Fatalf("want storage selector, got %v", ns)
	}
	plat.Storage.Placement.NodeSelector = nil
	ns, _, _ = placement.ForRole(plat, placement.RoleStorage)
	if ns["pool"] != "db" {
		t.Fatalf("want global fallback, got %v", ns)
	}
}

func TestApplyOpsJob(t *testing.T) {
	t.Parallel()
	plat := sdktypes.PlatformSpec{
		Storage: sdktypes.RolePodSpec{
			Placement: sdktypes.PlacementSpec{
				NodeSelector: map[string]string{"role": "storage"},
				Tolerations: []corev1.Toleration{{
					Key: "dedicated", Operator: corev1.TolerationOpExists, Effect: corev1.TaintEffectNoSchedule,
				}},
			},
		},
	}
	var spec corev1.PodSpec
	placement.ApplyOpsJob(&spec, plat)
	if spec.NodeSelector["role"] != "storage" || len(spec.Tolerations) != 1 {
		t.Fatalf("ops job scheduling=%+v", spec)
	}
}

func TestOpsJobSchedYAML(t *testing.T) {
	t.Parallel()
	plat := sdktypes.PlatformSpec{
		Placement: sdktypes.PlacementSpec{
			NodeSelector: map[string]string{"tarantool.example.org/schedule": "true"},
			Tolerations: []corev1.Toleration{{
				Key: "tarantool.example.org/nodegroup", Operator: "equal", Value: "standalone", Effect: corev1.TaintEffectNoSchedule,
			}},
		},
	}
	y := placement.OpsJobSchedYAML(plat)
	if !strings.Contains(y, "nodeSelector:") || !strings.Contains(y, "tarantool.example.org/schedule") {
		t.Fatalf("want nodeSelector, got %q", y)
	}
	if !strings.Contains(y, "tolerations:") || !strings.Contains(y, `"Equal"`) || !strings.Contains(y, "standalone") {
		t.Fatalf("want Equal toleration, got %q", y)
	}
	if placement.OpsJobSchedYAML(sdktypes.PlatformSpec{}) != "" {
		t.Fatal("empty platform must yield empty sched yaml")
	}
}

func TestForRole_nilTarantool(t *testing.T) {
	t.Parallel()
	ns, tol, aff := placement.ForRole(sdktypes.PlatformSpec{}, placement.RoleStorage)
	if ns != nil || tol != nil || aff != nil {
		t.Fatalf("expected nils, got %v %v %v", ns, tol, aff)
	}
}

func TestForRole_RouterAndStorage(t *testing.T) {
	t.Parallel()
	aff := &corev1.Affinity{}
	plat := sdktypes.PlatformSpec{
		Placement: sdktypes.PlacementSpec{NodeSelector: map[string]string{"pool": "db"}},
		Router: sdktypes.RolePodSpec{
			Placement: sdktypes.PlacementSpec{NodeSelector: map[string]string{"role": "router"}},
		},
		Storage: sdktypes.RolePodSpec{
			Placement: sdktypes.PlacementSpec{Affinity: aff},
		},
	}
	ns, _, _ := placement.ForRole(plat, placement.RoleRouter)
	if ns["role"] != "router" {
		t.Fatalf("router: %v", ns)
	}
	_, _, gotAff := placement.ForRole(plat, placement.RoleStorage)
	if gotAff != aff {
		t.Fatalf("storage affinity mismatch")
	}
	// no role placement → global
	plat.Router.Placement.NodeSelector = nil
	ns, _, _ = placement.ForRole(plat, placement.RoleRouter)
	if ns["pool"] != "db" {
		t.Fatalf("router fallback: %v", ns)
	}
}

func TestApply_AffinityOnly(t *testing.T) {
	t.Parallel()
	aff := &corev1.Affinity{}
	plat := sdktypes.PlatformSpec{
		Placement: sdktypes.PlacementSpec{Affinity: aff},
	}
	var spec corev1.PodSpec
	placement.Apply(&spec, plat, placement.RoleStorage)
	if spec.Affinity != aff {
		t.Fatal("affinity not applied")
	}
}

func TestApply_normalizesTolerationOperator(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   corev1.TolerationOperator
		want corev1.TolerationOperator
	}{
		{"lowercase equal", "equal", corev1.TolerationOpEqual},
		{"empty defaults Equal", "", corev1.TolerationOpEqual},
		{"already Equal", corev1.TolerationOpEqual, corev1.TolerationOpEqual},
		{"lowercase exists", "exists", corev1.TolerationOpExists},
		{"UPPER EXISTS", "EXISTS", corev1.TolerationOpExists},
		{"already Exists", corev1.TolerationOpExists, corev1.TolerationOpExists},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			plat := sdktypes.PlatformSpec{
				Placement: sdktypes.PlacementSpec{
					Tolerations: []corev1.Toleration{{
						Key: "k", Operator: tc.in, Value: "v", Effect: corev1.TaintEffectNoSchedule,
					}},
				},
			}
			var spec corev1.PodSpec
			placement.Apply(&spec, plat, placement.RoleStorage)
			if len(spec.Tolerations) != 1 || spec.Tolerations[0].Operator != tc.want {
				t.Fatalf("in=%q got %+v want %q", tc.in, spec.Tolerations, tc.want)
			}
		})
	}
}
