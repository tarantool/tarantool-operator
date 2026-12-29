package workload

import (
	"context"

	corev1 "k8s.io/api/core/v1"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/config"
	"tarantool-operator/pkg/sdk/workload/meta"
)

// Re-export meta constants for external call sites.
const (
	LabelRole    = meta.LabelRole
	LabelShard   = meta.LabelShard
	LabelReplica = meta.LabelReplica

	RoleStorage = meta.RoleStorage
	RoleRouter  = meta.RoleRouter

	DefaultAppPort     = meta.DefaultAppPort
	DefaultMetricsPort = meta.DefaultMetricsPort
)

// ConfigRestartResult is an alias for the config-package result type.
type ConfigRestartResult = config.ConfigRestartResult

func TopologyFingerprint(h *cluster.Handle) string {
	return config.TopologyFingerprint(h)
}

func ResolveJobsImage(h *cluster.Handle, fallbackDefault string) string {
	return config.ResolveJobsImage(h, fallbackDefault)
}

func CredentialEnv(h *cluster.Handle) []corev1.EnvVar {
	return config.CredentialEnv(h)
}

func UsesFileConfig(h *cluster.Handle) bool {
	return config.UsesFileConfig(h)
}

func FileConfigEnv(h *cluster.Handle) []corev1.EnvVar {
	return config.FileConfigEnv(h)
}

func FileConfigVolume(h *cluster.Handle) corev1.Volume {
	return config.FileConfigVolume(h)
}

func FileConfigVolumeMount() corev1.VolumeMount {
	return config.FileConfigVolumeMount()
}

func (r *Reconciler) configRec() *config.Reconciler {
	return &config.Reconciler{Client: r.Client, Scheme: r.Scheme}
}

// ReconcileClusterConfig ensures cluster ConfigMap.
//
// Deprecated: use config.Reconciler.ReconcileClusterConfig directly.
// Kept for callers that already hold workload.Reconciler during ReconcileCluster.
func (r *Reconciler) ReconcileClusterConfig(ctx context.Context, h *cluster.Handle) error {
	return r.configRec().ReconcileClusterConfig(ctx, h)
}

// ReconcileConfigPublish publishes config to the file Secret.
//
// Deprecated: use config.Reconciler.ReconcileConfigPublish directly.
func (r *Reconciler) ReconcileConfigPublish(ctx context.Context, h *cluster.Handle, jobsImage string) error {
	return r.configRec().ReconcileConfigPublish(ctx, h, jobsImage)
}

// ReconcileBootstrap runs the vshard bootstrap Job when hooks allow it.
//
// Deprecated: use config.Reconciler.ReconcileBootstrap directly.
func (r *Reconciler) ReconcileBootstrap(ctx context.Context, h *cluster.Handle, image string) (bool, error) {
	return r.configRec().ReconcileBootstrap(ctx, h, image)
}

// ReconcileConfigRestart rolls instances after config changes.
//
// Deprecated: use config.Reconciler.ReconcileConfigRestart directly.
func (r *Reconciler) ReconcileConfigRestart(ctx context.Context, h *cluster.Handle) (ConfigRestartResult, error) {
	return r.configRec().ReconcileConfigRestart(ctx, h)
}

func applyConfigRestartAnnotation(pod *corev1.Pod, h *cluster.Handle) {
	config.ApplyConfigRestartAnnotation(pod, h)
}

func appPodNeedsCentralConfigRecreate(pod *corev1.Pod, h *cluster.Handle) bool {
	return config.AppPodNeedsCentralConfigRecreate(pod, h)
}

func ServiceFQDN(name, namespace string) string { return meta.ServiceFQDN(name, namespace) }
