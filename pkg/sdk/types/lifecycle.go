package types

import (
	"strings"

	"tarantool-operator/pkg/sdk/platform"
)

const (
	pvcRetentionDelete      = "Delete"
	pvcRetentionRetain      = "Retain"
	scaleDownForce          = "Force"
	scaleDownForbid         = "Forbid"
	primaryUpdateSwitchover = "switchover"
	primaryUpdateRestart    = "restart"
)

// ApplyLifecycleAnnotations copies cluster lifecycle knobs from product annotations.
func ApplyLifecycleAnnotations(plat *PlatformSpec, ann map[string]string) {
	if plat == nil || len(ann) == 0 {
		return
	}
	if v := strings.TrimSpace(ann[platform.AnnPrimaryUpdateMethod]); v != "" {
		switch strings.ToLower(v) {
		case primaryUpdateSwitchover:
			plat.PrimaryUpdateMethod = primaryUpdateSwitchover
		case "recreate", primaryUpdateRestart:
			plat.PrimaryUpdateMethod = primaryUpdateRestart
		default:
			plat.PrimaryUpdateMethod = v
		}
	}
	if v := strings.TrimSpace(ann[platform.AnnPVCRetention]); v != "" {
		switch strings.ToLower(v) {
		case "delete":
			plat.PVCRetention = pvcRetentionDelete
		default:
			plat.PVCRetention = pvcRetentionRetain
		}
	}
	if v := strings.TrimSpace(ann[platform.AnnScaleDownPolicy]); v != "" {
		switch strings.ToLower(v) {
		case "force":
			plat.ScaleDownPolicy = scaleDownForce
		default:
			plat.ScaleDownPolicy = scaleDownForbid
		}
	}
	// The allow annotation lives on the product object. The platform object
	// that the workloads see does not carry it, so it is folded into the policy here.
	if strings.EqualFold(strings.TrimSpace(ann[platform.AnnAllowScaleDown]), "true") {
		plat.ScaleDownPolicy = scaleDownForce
	}
	if ann[platform.AnnMetricsService] == "true" {
		plat.ManagedServices.Metrics.Enabled = true
	}
	if ann[platform.AnnServiceMonitor] == "true" {
		plat.ManagedServices.ServiceMonitor.Enabled = true
	}
	if v := ann[platform.AnnServiceMonitor+"/interval"]; v != "" {
		plat.ManagedServices.ServiceMonitor.Interval = v
	}
	if v := ann[platform.AnnServiceMonitor+"/path"]; v != "" {
		plat.ManagedServices.ServiceMonitor.ScrapePath = v
	}
	if ann[platform.AnnPrometheusRule] == "true" {
		plat.ManagedServices.PrometheusRule.Enabled = true
	}
	if ann[platform.AnnPodRecovery] == "true" {
		plat.PodRecoveryEnabled = true
	}
}
