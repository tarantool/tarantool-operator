// Package failure builds the status.failure block from a pipeline error.
// The catalog lists only reasons that the pipeline emits, each with one fix hint.
package failure

import (
	"sort"
	"strings"

	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
	"tarantool-operator/pkg/sdk/k8scheck"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

// Reasons are public API: users match on them. Do not rename.
const (
	ReasonInvalidConfig  = "InvalidConfig"
	ReasonConfigError    = "ConfigError"
	ReasonRestoreError   = "RestoreError"
	ReasonRecoveryFailed = "RecoveryFailed"
	ReasonWorkloadFailed = "WorkloadFailed"
	ReasonPostConfig     = "PostConfigError"
	ReasonAddonFailed    = "AddonFailed"
)

// MaxMessageLen caps status.failure.message. Longer errors are cut and end with "...".
const MaxMessageLen = 2048

var fixes = map[string]string{
	ReasonInvalidConfig:  "correct spec.config at the key path in the message, a schema error blocks the config publish",
	ReasonConfigError:    "read the message and the operator log, then check the cluster ConfigMap and the config Jobs: kubectl get jobs -l app.kubernetes.io/instance=<cluster>",
	ReasonRestoreError:   "read the restore Job log: kubectl logs job/<restore job>, then check spec.restore and the S3 Secret",
	ReasonRecoveryFailed: "list the PVCs of the cluster and look for a Lost or pvc-unusable one: replace it with the pvc-replace annotation or restore from a backup",
	ReasonWorkloadFailed: "read the message. A config schema error means spec.config needs correcting at the key path shown. Otherwise describe the object it names: kubectl describe pod or pvc, then check the StorageClass, tolerations and resources",
	ReasonPostConfig:     "read the message and the logs of the bootstrap, rebalance and discover Jobs: kubectl get jobs -l app.kubernetes.io/instance=<cluster>",
	ReasonAddonFailed:    "check spec.backup, spec.spaces and spec.externalReplication, and the logs of the matching Job or CronJob",
}

// FixFor returns the catalog fix for a reason, or an empty string.
func FixFor(reason string) string {
	return fixes[reason]
}

// Reasons lists the cataloged reasons in a stable order.
func Reasons() []string {
	out := make([]string, 0, len(fixes))
	for r := range fixes {
		out = append(out, r)
	}
	sort.Strings(out)
	return out
}

// Build makes the status block. A fix embedded in the error text ("...; fix: ...")
// wins over the catalog. The first object ref names the object at fault.
func Build(reason, detail string, refs ...sdktypes.ObjectRef) *commonv1.FailureStatus {
	msg, fix := k8scheck.SplitFix(detail)
	if fix == "" {
		fix = FixFor(reason)
	}
	if len(msg) > MaxMessageLen {
		msg = msg[:MaxMessageLen] + "..."
	}
	f := &commonv1.FailureStatus{Reason: reason, Message: strings.TrimSpace(msg), Fix: fix}
	if len(refs) > 0 {
		f.ObjectKind = refs[0].Kind
		f.ObjectName = refs[0].Name
	}
	return f
}
