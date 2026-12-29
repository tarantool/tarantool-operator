package backup

import (
	"context"
	"fmt"
	"strings"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/jobs"
	"tarantool-operator/pkg/sdk/k8sbuild"
	"tarantool-operator/pkg/sdk/k8scheck"
	sdknaming "tarantool-operator/pkg/sdk/naming"
	"tarantool-operator/pkg/sdk/placement"
	"tarantool-operator/pkg/sdk/platform"
	"tarantool-operator/pkg/sdk/topology"
	"tarantool-operator/pkg/sdk/tt"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

const (
	defaultBoxSchedule      = "0 2 * * *"
	defaultHotMemtxSchedule = "0 2 * * *"
	defaultReplicaSchedule  = "0 3 * * 0"
	defaultWalSchedule      = "*/15 * * * *"
	walEnvFalse             = "false"
	walEnvTrue              = "true"

	scriptCMSuffix = "-backup-scripts"

	jobLabelKey   = platform.AnnJob
	tlsVolumeName = "tarantool-tls"
)

// Mode identifiers (CronJob / script key suffixes).
const ModeBox = "box"

// Legacy backup mode names removed from reconcile; kept for deleteMode cleanup on upgrade.
const (
	legacyModeHotMemtx    = "hot-memtx"
	legacyModeReplicaCold = "replica-cold"
	legacyModeWal         = "wal"
)

// Restore annotation keys (product status uses the same strings).
const (
	AnnotationRestoreDone      = platform.AnnRestoreFingerprint
	AnnotationRestoreCredsDone = platform.AnnRestoreCredsFingerprint
	AnnotationRestoreRetry     = platform.AnnRestoreRetry
)

// Restore phase strings for status mapping.
const (
	PhaseIdle      = "Idle"
	PhasePending   = "Pending"
	PhaseRunning   = "Running"
	PhaseSucceeded = "Succeeded"
	PhaseFailed    = "Failed"
)

// Manager reconciles the full (box.backup) CronJob; deprecated modes are removed.
type Manager struct {
	Client client.Client
	Scheme *runtime.Scheme
}

// Target selects Job/CronJob owner and optional naming (multi-CR ops CRs).
type Target struct {
	Owner client.Object
}

func (t Target) owner(h *cluster.Handle) client.Object {
	if t.Owner != nil {
		return t.Owner
	}
	if h == nil || h.Object == nil {
		return nil
	}
	return h.Object
}

// Result describes backup reconcile outcome.
type Result struct {
	Configured bool
	CronJob    string // primary (box) or first enabled; comma-separated when multiple
	CronJobs   []string
	Message    string
}

// Observe reports whether any backup mode is enabled (status helper).
func Observe(h *cluster.Handle) Result {
	if h == nil || !h.Ops.Backup.Enabled {
		return Result{Message: "backup not configured"}
	}
	name := ModeCronJobName(h, ModeBox)
	return Result{
		Configured: true,
		CronJob:    name,
		CronJobs:   []string{name},
		Message:    "backup enabled",
	}
}

// ModeCronJobName is the owned CronJob for a backup mode.
func ModeCronJobName(h *cluster.Handle, mode string) string {
	return h.Instance() + "-backup-" + mode
}

// scriptsConfigMapName names the script ConfigMap of one owner. The ConfigMap
// has a single controller owner, so each one-shot TarantoolBackup gets its own
// and the scheduled CronJob keeps the cluster-wide name.
func scriptsConfigMapName(h *cluster.Handle, target Target) string {
	if target.Owner == nil {
		return h.Instance() + scriptCMSuffix
	}
	return h.Instance() + "-" + target.Owner.GetName() + scriptCMSuffix
}

// Reconcile ensures the full (box) backup CronJob and removes deprecated mode CronJobs.
func (m *Manager) Reconcile(ctx context.Context, h *cluster.Handle, image string) (Result, error) {
	return m.ReconcileTarget(ctx, h, image, Target{})
}

// ReconcileTarget ensures backup CronJob owned by Target.Owner when set.
func (m *Manager) ReconcileTarget(ctx context.Context, h *cluster.Handle, image string, target Target) (Result, error) {
	res := Observe(h)
	spec := h.Ops.Backup
	if !spec.Enabled {
		if err := m.deleteAllOwned(ctx, h, target); err != nil {
			return res, err
		}
		res.Message = "backup disabled; CronJobs removed if present"
		return res, nil
	}
	if strings.TrimSpace(spec.Destination) == "" {
		return res, fmt.Errorf("spec.backup.destination is required when a backup mode is enabled")
	}
	if strings.TrimSpace(spec.S3SecretRef) == "" {
		return res, fmt.Errorf("spec.backup.s3SecretRef is required when a backup mode is enabled")
	}
	if strings.TrimSpace(image) == "" {
		return res, fmt.Errorf("jobs image is required for backup CronJob")
	}

	shards, rf := topology.StorageShardsRF(h.Plat.Topology)
	if shards < 1 || rf < 1 {
		return res, fmt.Errorf("backup requires config.groups.storages topology with at least one replicaset and replica")
	}

	if err := m.ensureScriptsConfigMap(ctx, h, target); err != nil {
		return res, err
	}

	for _, mode := range []string{legacyModeHotMemtx, legacyModeReplicaCold, legacyModeWal} {
		if err := m.deleteMode(ctx, h, target, mode); err != nil {
			return res, err
		}
	}

	if err := m.ensureModeCronJob(ctx, h, image, shards, rf, ModeBox, target); err != nil {
		return res, err
	}
	active := []string{ModeCronJobName(h, ModeBox)}

	res.Configured = true
	res.CronJobs = active
	res.CronJob = strings.Join(active, ",")
	res.Message = fmt.Sprintf("backup CronJobs %s dest=%q", res.CronJob, bucketPath(spec.Destination))
	return res, nil
}

func (m *Manager) deleteAllOwned(ctx context.Context, h *cluster.Handle, target Target) error {
	for _, mode := range []string{ModeBox, legacyModeHotMemtx, legacyModeReplicaCold, legacyModeWal} {
		if err := m.deleteMode(ctx, h, target, mode); err != nil {
			return err
		}
	}
	return m.deleteNamed(ctx, h, target, scriptsConfigMapName(h, target))
}

func (m *Manager) deleteMode(ctx context.Context, h *cluster.Handle, target Target, mode string) error {
	return m.deleteNamed(ctx, h, target, ModeCronJobName(h, mode))
}

func (m *Manager) deleteNamed(ctx context.Context, h *cluster.Handle, _ Target, names ...string) error {
	ns := h.Namespace()
	for _, name := range names {
		if name == "" {
			continue
		}
		cj := &batchv1.CronJob{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns}}
		if err := m.Client.Delete(ctx, cj); err != nil && !apierrors.IsNotFound(err) {
			return err
		}
		cm := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns}}
		if err := m.Client.Delete(ctx, cm); err != nil && !apierrors.IsNotFound(err) {
			return err
		}
	}
	return nil
}

func (m *Manager) ensureScriptsConfigMap(ctx context.Context, h *cluster.Handle, target Target) error {
	cm := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: scriptsConfigMapName(h, target), Namespace: h.Namespace()}}
	owner := target.owner(h)
	_, err := controllerutil.CreateOrUpdate(ctx, m.Client, cm, func() error {
		if err := controllerutil.SetControllerReference(owner, cm, m.Scheme); err != nil {
			return err
		}
		cm.Labels = jobs.Labels(h, "backup")
		cm.Data = map[string]string{
			"backup-orchestrate.sh": tt.BackupOrchestrateScript(),
			"backup-member.sh":      tt.BackupMemberScript(),
			scriptBackupBox:         tt.BackupOrchestrateScript(),
		}
		return nil
	})
	return err
}

type modeRuntime struct {
	scriptFile string
	schedule   string
	retention  int32
	retHours   int32
	jobKind    string
}

func modeRuntimeFor(spec sdktypes.BackupSpec, mode string) modeRuntime {
	if mode != ModeBox {
		return modeRuntime{jobKind: "backup-" + mode}
	}
	sched := defaultBoxSchedule
	if strings.TrimSpace(spec.Schedule) != "" {
		sched = spec.Schedule
	}
	return modeRuntime{
		scriptFile: scriptBackupBox, schedule: sched,
		retention: spec.Retention, jobKind: "backup-box",
	}
}

func (m *Manager) ensureModeCronJob(
	ctx context.Context,
	h *cluster.Handle,
	image string,
	shards, rf int,
	mode string,
	target Target,
) error {
	spec := h.Ops.Backup
	rt := modeRuntimeFor(spec, mode)
	cjName := ModeCronJobName(h, mode)
	owner := target.owner(h)
	cj := &batchv1.CronJob{ObjectMeta: metav1.ObjectMeta{
		Name: cjName, Namespace: h.Namespace(),
	}}
	_, err := controllerutil.CreateOrUpdate(ctx, m.Client, cj, func() error {
		if err := controllerutil.SetControllerReference(owner, cj, m.Scheme); err != nil {
			return err
		}
		cj.Labels = jobs.Labels(h, rt.jobKind)
		cj.Spec.Schedule = rt.schedule
		cj.Spec.SuccessfulJobsHistoryLimit = int32Ptr(1)
		cj.Spec.FailedJobsHistoryLimit = int32Ptr(1)
		ttl := jobs.TTLAfterFinished
		vols, mounts, env, err := m.orchestratorPodAssets(ctx, h, image, shards, rf, mode, rt, target)
		if err != nil {
			return err
		}
		podSpec := k8sbuild.OnFailurePodSpec(jobs.ServiceAccountName(h.Object), []corev1.Container{{
			Name:         containerBackup,
			Image:        image,
			Command:      tt.ShellFileCommand("/scripts/"+rt.scriptFile, tt.BackupOrchestrateScript()),
			Env:          env,
			EnvFrom:      []corev1.EnvFromSource{{SecretRef: &corev1.SecretEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: spec.S3SecretRef}}}},
			VolumeMounts: mounts,
		}}, vols)
		placement.ApplyOpsJob(&podSpec, h.Plat)
		probe := &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: cjName, Namespace: h.Namespace()},
			Spec:       podSpec,
		}
		if err := k8scheck.Pod(probe); err != nil {
			return fmt.Errorf("backup CronJob %s pod template: %w", mode, err)
		}
		cj.Spec.JobTemplate = batchv1.JobTemplateSpec{
			ObjectMeta: metav1.ObjectMeta{Labels: jobs.Labels(h, rt.jobKind)},
			Spec: batchv1.JobSpec{
				TTLSecondsAfterFinished: &ttl,
				Template: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: jobs.Labels(h, rt.jobKind)},
					Spec:       podSpec,
				},
			},
		}
		return nil
	})
	return err
}

func (m *Manager) orchestratorPodAssets(
	ctx context.Context,
	h *cluster.Handle,
	image string,
	shards, rf int,
	mode string,
	rt modeRuntime,
	target Target,
) ([]corev1.Volume, []corev1.VolumeMount, []corev1.EnvVar, error) {
	spec := h.Ops.Backup
	instance := h.Instance()
	vols := []corev1.Volume{{
		Name: "backup-script",
		VolumeSource: corev1.VolumeSource{
			ConfigMap: &corev1.ConfigMapVolumeSource{
				LocalObjectReference: corev1.LocalObjectReference{Name: scriptsConfigMapName(h, target)},
				DefaultMode:          int32Ptr(0o555),
			},
		},
	}}
	mounts := []corev1.VolumeMount{k8sbuild.ReadOnlyMount("backup-script", "/scripts")}
	walEnabled := walEnvFalse
	if h.Plat.Persistence.WALEnabled {
		walEnabled = walEnvTrue
	}
	cred := sdknaming.CredentialsSecretName(instance)
	env := []corev1.EnvVar{
		{Name: "BACKUP_MODE", Value: mode},
		{Name: "REPLICASET_COUNT", Value: fmt.Sprintf("%d", shards)},
		{Name: "REPLICA_COUNT", Value: fmt.Sprintf("%d", rf)},
		{Name: jobEnvInstance, Value: instance},
		{Name: jobEnvNamespace, Value: h.Namespace()},
		{Name: "BUCKET", Value: bucketPath(spec.Destination)},
		{Name: "S3_PREFIX", Value: ""},
		{Name: "S3_SECRET", Value: spec.S3SecretRef},
		{Name: "CREDENTIALS_SECRET", Value: cred},
		{Name: "SCRIPTS_CM", Value: scriptsConfigMapName(h, target)},
		{Name: "JOBS_IMAGE", Value: image},
		{Name: "JOBS_SA", Value: jobs.ServiceAccountName(h.Object)},
		{Name: "WAL_ENABLED", Value: walEnabled},
		{Name: "TARANTOOL_PORT", Value: "3301"},
		{Name: "RETENTION_COUNT", Value: fmt.Sprintf("%d", rt.retention)},
		{Name: "RETENTION_HOURS", Value: fmt.Sprintf("%d", rt.retHours)},
		{
			Name: jobEnvTTUser,
			ValueFrom: &corev1.EnvVarSource{
				SecretKeyRef: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: cred},
					Key:                  secretKeyUsername,
				},
			},
		},
		{
			Name: jobEnvTTPassword,
			ValueFrom: &corev1.EnvVarSource{
				SecretKeyRef: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: cred},
					Key:                  secretKeyPassword,
				},
			},
		},
	}
	vols, mounts, env, err := appendTrustBundle(ctx, m.Client, h, vols, mounts, env)
	if err != nil {
		return nil, nil, nil, err
	}
	vols, mounts, env = appendOpsTLS(h, vols, mounts, env)
	if sched := placement.OpsJobSchedYAML(h.Plat); sched != "" {
		env = append(env, corev1.EnvVar{Name: "MEMBER_SCHED_YAML", Value: sched})
	}
	if members, err := EnumerateStorageMembers(h); err == nil {
		if targets := BackupTargetsEnv(members); targets != "" {
			env = append(env, corev1.EnvVar{Name: "BACKUP_TARGETS", Value: targets})
		}
	}
	return vols, mounts, env, nil
}

func bucketPath(dest string) string {
	d := strings.TrimSpace(dest)
	d = strings.TrimPrefix(d, "s3://")
	return strings.TrimSuffix(d, "/")
}

func int32Ptr(v int32) *int32 { return &v }

func appendOpsTLS(
	h *cluster.Handle,
	vols []corev1.Volume,
	mounts []corev1.VolumeMount,
	env []corev1.EnvVar,
) ([]corev1.Volume, []corev1.VolumeMount, []corev1.EnvVar) {
	plat := h.Plat
	sec := strings.TrimSpace(plat.TLS.ExistingSecret)
	if !plat.TLS.Enabled && sec == "" {
		return vols, mounts, env
	}
	if sec == "" {
		sec = sdknaming.TLSCertificateSecretName(h.Instance())
	}
	mount := strings.TrimSpace(plat.TLS.MountPath)
	if mount == "" {
		mount = tt.DefaultTLSMountPath
	}
	vols = append(vols, corev1.Volume{
		Name: tlsVolumeName,
		VolumeSource: corev1.VolumeSource{
			Secret: &corev1.SecretVolumeSource{SecretName: sec},
		},
	})
	mounts = append(mounts, k8sbuild.ReadOnlyMount(tlsVolumeName, mount))
	if !hasEnv(env, "TT_SSL_CA") {
		env = append(env,
			corev1.EnvVar{Name: "TT_SSL_CA", Value: mount + "/ca.crt"},
			corev1.EnvVar{Name: "TT_SSL_CERT", Value: mount + "/tls.crt"},
			corev1.EnvVar{Name: "TT_SSL_KEY", Value: mount + "/tls.key"},
		)
	}
	if !hasEnv(env, "TLS_SECRET") {
		env = append(env, corev1.EnvVar{Name: "TLS_SECRET", Value: sec})
	}
	return vols, mounts, env
}

func hasEnv(env []corev1.EnvVar, name string) bool {
	for _, e := range env {
		if e.Name == name {
			return true
		}
	}
	return false
}

const trustBundleVolumeName = "ca-trust-bundle"
const trustBundleMountPath = "/etc/ssl/tarantool-trust"
const trustBundleFileName = "ca-bundle.crt"

func appendTrustBundle(
	ctx context.Context,
	c client.Client,
	h *cluster.Handle,
	vols []corev1.Volume,
	mounts []corev1.VolumeMount,
	env []corev1.EnvVar,
) ([]corev1.Volume, []corev1.VolumeMount, []corev1.EnvVar, error) {
	return cluster.AppendTrustBundle(ctx, c, h, trustBundleVolumeName, trustBundleMountPath, trustBundleFileName, vols, mounts, env)
}

func patchAnnotation(ctx context.Context, c client.Client, obj client.Object, key, value string) error {
	return cluster.PatchAnnotation(ctx, c, obj, key, value)
}

// OneShotResult describes a manual backup Job.
type OneShotResult struct {
	JobName string
	Phase   string
	Message string
	Done    bool
}

// ReconcileOneShot creates or observes a one-shot box backup Job (TarantoolBackup).
func (m *Manager) ReconcileOneShot(ctx context.Context, h *cluster.Handle, image, jobName string, target Target) (OneShotResult, error) {
	res := OneShotResult{JobName: jobName, Phase: PhasePending}
	spec := h.Ops.Backup
	if !spec.Enabled {
		res.Phase = PhaseIdle
		res.Message = "backup not enabled"
		return res, nil
	}
	if strings.TrimSpace(spec.Destination) == "" || strings.TrimSpace(spec.S3SecretRef) == "" {
		return res, fmt.Errorf("backup destination and s3SecretRef are required")
	}
	if strings.TrimSpace(image) == "" {
		return res, fmt.Errorf("jobs image is required for backup Job")
	}
	shards, rf := topology.StorageShardsRF(h.Plat.Topology)
	if shards < 1 || rf < 1 {
		return res, fmt.Errorf("backup requires storage topology")
	}
	if err := m.ensureScriptsConfigMap(ctx, h, target); err != nil {
		return res, err
	}
	rt := modeRuntimeFor(spec, ModeBox)
	vols, mounts, env, err := m.orchestratorPodAssets(ctx, h, image, shards, rf, ModeBox, rt, target)
	if err != nil {
		return res, err
	}
	owner := target.owner(h)
	podSpec := k8sbuild.OnFailurePodSpec(jobs.ServiceAccountName(h.Object), []corev1.Container{{
		Name:         containerBackup,
		Image:        image,
		Command:      tt.ShellFileCommand("/scripts/"+rt.scriptFile, tt.BackupOrchestrateScript()),
		Env:          env,
		EnvFrom:      []corev1.EnvFromSource{{SecretRef: &corev1.SecretEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: spec.S3SecretRef}}}},
		VolumeMounts: mounts,
	}}, vols)
	placement.ApplyOpsJob(&podSpec, h.Plat)
	job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: jobName, Namespace: h.Namespace()}}
	err = m.Client.Get(ctx, client.ObjectKeyFromObject(job), job)
	if apierrors.IsNotFound(err) {
		ttl := jobs.TTLAfterFinished
		job = &batchv1.Job{
			ObjectMeta: k8sbuild.ObjectMeta(jobName, h.Namespace(), jobs.Labels(h, "backup-box")),
			Spec: batchv1.JobSpec{
				TTLSecondsAfterFinished: &ttl,
				Template: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: jobs.Labels(h, "backup-box")},
					Spec:       podSpec,
				},
			},
		}
		if err := controllerutil.SetControllerReference(owner, job, m.Scheme); err != nil {
			return res, err
		}
		if err := m.Client.Create(ctx, job); err != nil {
			return res, err
		}
		res.Message = "backup job created"
		return res, nil
	}
	if err != nil {
		return res, err
	}
	if job.Status.Succeeded > 0 {
		res.Done = true
		res.Phase = PhaseSucceeded
		res.Message = "backup job succeeded"
		return res, nil
	}
	if job.Status.Failed > 0 {
		res.Phase = PhaseFailed
		return res, jobs.Failf(jobName)
	}
	res.Phase = PhaseRunning
	res.Message = "backup job running"
	return res, nil
}
