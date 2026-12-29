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
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/jobs"
	"tarantool-operator/pkg/sdk/k8sbuild"
	"tarantool-operator/pkg/sdk/placement"
	"tarantool-operator/pkg/sdk/platform"
	"tarantool-operator/pkg/sdk/topology"
	"tarantool-operator/pkg/sdk/tt"
)

const restoreScriptKey = "restore.sh"

// RestoreManager runs a one-shot restore Job (S3 → PVC).
type RestoreManager struct {
	Client client.Client
	Scheme *runtime.Scheme
}

// RestoreOptions configures restore reconciliation (multi-CR ops CRs use StatusOnly).
type RestoreOptions struct {
	Owner              client.Object
	StatusOnly         bool
	AppliedFingerprint string
	CredsAppliedFP     string
	JobPrefix          string
}

func (o RestoreOptions) owner(h *cluster.Handle) client.Object {
	if o.Owner != nil {
		return o.Owner
	}
	if h == nil || h.Object == nil {
		return nil
	}
	return h.Object
}

// RestoreResult describes restore progress.
type RestoreResult struct {
	Needed      bool
	InProgress  bool
	Done        bool
	JobName     string
	Phase       string
	Message     string
	Fingerprint string
}

// RestoreNeeded reports whether restore is requested and not yet applied.
func RestoreNeeded(h *cluster.Handle) bool {
	return RestoreNeededOpts(h, RestoreOptions{})
}

// RestoreNeededOpts reports whether restore should run with optional status-only tracking.
func RestoreNeededOpts(h *cluster.Handle, opts RestoreOptions) bool {
	if h == nil || !h.Ops.Restore.Enabled {
		return false
	}
	fp := RestoreFingerprint(h)
	if opts.StatusOnly {
		return strings.TrimSpace(opts.AppliedFingerprint) != fp
	}
	if a := h.Object.GetAnnotations(); a != nil && a[AnnotationRestoreDone] == fp {
		return false
	}
	return true
}

// RestoreFingerprint identifies the restore intent.
func RestoreFingerprint(h *cluster.Handle) string {
	dest, secret, archive, kind, includeWal := restoreResolve(h)
	return dest + "|" + secret + "|" + archive + "|" + kind + "|" + includeWal
}

func restoreResolve(h *cluster.Handle) (string, string, string, string, string) {
	includeWal := "true"
	r := h.Ops.Restore
	dest := strings.TrimSpace(r.Destination)
	secret := strings.TrimSpace(r.S3SecretRef)
	archive := strings.TrimSpace(r.Archive)
	kind := strings.TrimSpace(r.Kind)
	if r.IncludeWal != nil && !*r.IncludeWal {
		includeWal = walEnvFalse
	}
	if kind == "" {
		kind = "auto"
	}
	if dest == "" {
		dest = strings.TrimSpace(h.Ops.Backup.Destination)
	}
	if secret == "" {
		secret = strings.TrimSpace(h.Ops.Backup.S3SecretRef)
	}
	dest = strings.TrimSuffix(strings.TrimPrefix(dest, "s3://"), "/")
	return dest, secret, archive, kind, includeWal
}

func restoreJobName(h *cluster.Handle, prefix string) string {
	if strings.TrimSpace(prefix) != "" {
		return prefix
	}
	return fmt.Sprintf("%s-restore-%d", h.Instance(), h.Object.GetGeneration())
}

func restoreMemberJobName(h *cluster.Handle, prefix string, shard, replica int) string {
	return fmt.Sprintf("%s-%d-%d", restoreJobName(h, prefix), shard, replica)
}

// restoreScriptCMName names the script ConfigMap of one restore. A ConfigMap
// has a single controller owner, so each TarantoolRestore needs its own.
func restoreScriptCMName(h *cluster.Handle, opts RestoreOptions) string {
	if opts.Owner == nil {
		return h.Instance() + "-restore-script"
	}
	return h.Instance() + "-" + opts.Owner.GetName() + "-restore-script"
}

// Reconcile drains storage pods, restores each member PVC via its own Job, then marks done.
func (m *RestoreManager) Reconcile(ctx context.Context, h *cluster.Handle, image string) (RestoreResult, error) {
	return m.ReconcileOpts(ctx, h, image, RestoreOptions{})
}

// ReconcileOpts runs restore with optional ops CR owner and status-only completion.
func (m *RestoreManager) ReconcileOpts(ctx context.Context, h *cluster.Handle, image string, opts RestoreOptions) (RestoreResult, error) {
	res := RestoreResult{Phase: PhaseIdle}
	if h == nil {
		return res, fmt.Errorf("restore: nil handle")
	}
	if !RestoreNeededOpts(h, opts) {
		if h.Ops.Restore.Enabled {
			res.Done = true
			res.Phase = PhaseSucceeded
			res.Message = "restore already applied"
			res.Fingerprint = RestoreFingerprint(h)
		}
		return res, nil
	}
	res.Needed = true
	res.Fingerprint = RestoreFingerprint(h)
	dest, secret, archive, kind, includeWal := restoreResolve(h)
	if dest == "" || secret == "" {
		return res, fmt.Errorf("restore requires destination and s3SecretRef (or via spec.backup)")
	}
	if strings.TrimSpace(image) == "" {
		return res, fmt.Errorf("jobs image required for restore")
	}
	shards, rf := topology.StorageShardsRF(h.Plat.Topology)
	if shards < 1 || rf < 1 {
		return res, fmt.Errorf("restore requires config.groups.storages topology with at least one replicaset and replica")
	}

	res.JobName = restoreJobName(h, opts.JobPrefix)
	if err := m.ensureRestoreScript(ctx, h, opts); err != nil {
		return res, err
	}
	members, err := restoreMembersFromHandle(h, opts.JobPrefix)
	if err != nil {
		return res, err
	}
	// Hold the storage back first: the replicaset controller recreates a deleted
	// pod at once, and the restore Jobs need its volumes while no pod uses them.
	if err := m.holdStorage(ctx, h, res.Fingerprint); err != nil {
		return res, err
	}
	gone, err := m.ensureStoragePodsGone(ctx, h, members)
	if err != nil {
		return res, err
	}
	if !gone {
		res.InProgress = true
		res.Phase = PhasePending
		res.Message = "waiting for storage pods to terminate before attaching PVCs"
		return res, nil
	}
	return m.reconcileRestoreMemberJobs(ctx, h, opts, res, image, dest, secret, archive, kind, includeWal, members)
}

func (m *RestoreManager) reconcileRestoreMemberJobs(
	ctx context.Context,
	h *cluster.Handle,
	opts RestoreOptions,
	res RestoreResult,
	image, dest, secret, archive, kind, includeWal string,
	members []restoreMember,
) (RestoreResult, error) {
	st, err := m.observeMemberJobs(ctx, h, members)
	if err != nil {
		return res, err
	}
	if st.missing > 0 {
		if err := m.createMissingMemberJobs(ctx, h, image, dest, secret, archive, kind, includeWal, members, opts); err != nil {
			return res, err
		}
		res.InProgress = true
		res.Phase = PhasePending
		res.Message = fmt.Sprintf("restore member jobs created (%d)", len(members))
		return res, nil
	}
	if st.allSucceeded {
		if err := m.releaseStorage(ctx, h); err != nil {
			return res, err
		}
		if !opts.StatusOnly {
			if err := patchAnnotation(ctx, m.Client, h.Object, AnnotationRestoreDone, res.Fingerprint); err != nil {
				return res, err
			}
		}
		res.Done = true
		res.Phase = PhaseSucceeded
		res.Message = "restore succeeded; storage pods will be recreated"
		return res, nil
	}
	if st.anyFailed {
		return m.handleFailedMemberJobs(ctx, h, members, res, opts)
	}
	res.InProgress = true
	res.Phase = PhaseRunning
	res.Message = "restore member jobs running"
	return res, nil
}

type restoreMember struct {
	shard, replica int
	name           string
	podName        string
}

type memberJobsStatus struct {
	allSucceeded bool
	anyFailed    bool
	missing      int
}

func restoreMembersFromHandle(h *cluster.Handle, prefix string) ([]restoreMember, error) {
	storage, err := EnumerateStorageMembers(h)
	if err != nil {
		return nil, err
	}
	out := make([]restoreMember, 0, len(storage))
	for _, m := range storage {
		out = append(out, restoreMember{
			shard:   m.Shard,
			replica: m.Replica,
			podName: m.PodName,
			name:    restoreMemberJobName(h, prefix, m.Shard, m.Replica),
		})
	}
	return out, nil
}

func (m *RestoreManager) observeMemberJobs(ctx context.Context, h *cluster.Handle, members []restoreMember) (memberJobsStatus, error) {
	st := memberJobsStatus{allSucceeded: true}
	for _, mem := range members {
		job := &batchv1.Job{}
		err := m.Client.Get(ctx, types.NamespacedName{Namespace: h.Namespace(), Name: mem.name}, job)
		if apierrors.IsNotFound(err) {
			st.missing++
			st.allSucceeded = false
			continue
		}
		if err != nil {
			return st, err
		}
		if job.Status.Succeeded > 0 {
			continue
		}
		st.allSucceeded = false
		if job.Status.Failed > 0 {
			st.anyFailed = true
		}
	}
	return st, nil
}

func (m *RestoreManager) createMissingMemberJobs(
	ctx context.Context,
	h *cluster.Handle,
	image, dest, secret, archive, kind, includeWal string,
	members []restoreMember,
	opts RestoreOptions,
) error {
	for _, mem := range members {
		job := &batchv1.Job{}
		err := m.Client.Get(ctx, types.NamespacedName{Namespace: h.Namespace(), Name: mem.name}, job)
		if err == nil {
			continue
		}
		if !apierrors.IsNotFound(err) {
			return err
		}
		j, err := m.buildRestoreMemberJob(ctx, h, image, mem.name, dest, secret, archive, kind, includeWal, mem.shard, mem.replica, mem.podName, opts)
		if err != nil {
			return err
		}
		if err := m.Client.Create(ctx, j); err != nil && !apierrors.IsAlreadyExists(err) {
			return err
		}
	}
	return nil
}

func (m *RestoreManager) handleFailedMemberJobs(
	ctx context.Context,
	h *cluster.Handle,
	members []restoreMember,
	res RestoreResult,
	opts RestoreOptions,
) (RestoreResult, error) {
	fp := RestoreFingerprint(h)
	if !opts.StatusOnly {
		if a := h.Object.GetAnnotations(); a != nil && a[AnnotationRestoreRetry] == fp {
			for _, mem := range members {
				job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: mem.name, Namespace: h.Namespace()}}
				if err := m.Client.Delete(ctx, job); err != nil && !apierrors.IsNotFound(err) {
					return res, err
				}
			}
			if err := patchAnnotation(ctx, m.Client, h.Object, AnnotationRestoreRetry, ""); err != nil {
				return res, err
			}
			res.InProgress = true
			res.Phase = PhasePending
			res.Message = "failed restore jobs deleted; will recreate (restore-retry)"
			return res, nil
		}
	}
	res.Phase = PhaseFailed
	return res, fmt.Errorf("%w; annotate %s=%s to retry", jobs.Failf(res.JobName), AnnotationRestoreRetry, fp)
}

// holdStorage marks the cluster as restoring. The replicaset controller creates
// no storage pod while the annotation is set. It stays set when a member Job
// fails: a half-restored volume must not be handed to a starting pod.
func (m *RestoreManager) holdStorage(ctx context.Context, h *cluster.Handle, fingerprint string) error {
	if h.Object.GetAnnotations()[platform.AnnRestoreInProgress] == fingerprint {
		return nil
	}
	return patchAnnotation(ctx, m.Client, h.Object, platform.AnnRestoreInProgress, fingerprint)
}

func (m *RestoreManager) releaseStorage(ctx context.Context, h *cluster.Handle) error {
	return cluster.RemoveAnnotation(ctx, m.Client, h.Object, platform.AnnRestoreInProgress)
}

func (m *RestoreManager) ensureStoragePodsGone(ctx context.Context, h *cluster.Handle, members []restoreMember) (bool, error) {
	allGone := true
	for _, mem := range members {
		pod := &corev1.Pod{}
		err := m.Client.Get(ctx, types.NamespacedName{Namespace: h.Namespace(), Name: mem.podName}, pod)
		if apierrors.IsNotFound(err) {
			continue
		}
		if err != nil {
			return false, err
		}
		allGone = false
		if pod.DeletionTimestamp == nil {
			if err := m.Client.Delete(ctx, pod); err != nil && !apierrors.IsNotFound(err) {
				return false, err
			}
		}
	}
	return allGone, nil
}

func (m *RestoreManager) ensureRestoreScript(ctx context.Context, h *cluster.Handle, opts RestoreOptions) error {
	owner := opts.owner(h)
	cm := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: restoreScriptCMName(h, opts), Namespace: h.Namespace()}}
	_, err := controllerutil.CreateOrUpdate(ctx, m.Client, cm, func() error {
		if err := controllerutil.SetControllerReference(owner, cm, m.Scheme); err != nil {
			return err
		}
		cm.Labels = jobs.Labels(h, "restore")
		cm.Data = map[string]string{restoreScriptKey: tt.RestoreScript()}
		return nil
	})
	return err
}

func (m *RestoreManager) buildRestoreMemberJob(
	ctx context.Context,
	h *cluster.Handle,
	image, name, dest, secret, archive, kind, includeWal string,
	shard, replica int,
	podName string,
	opts RestoreOptions,
) (*batchv1.Job, error) {
	vols, mounts := jobs.PodMemberVolumes(podName, shard, replica, h.Plat.Persistence.WALEnabled)
	mode := int32(0o555)
	vols = append(vols, corev1.Volume{
		Name: "restore-script",
		VolumeSource: corev1.VolumeSource{
			ConfigMap: &corev1.ConfigMapVolumeSource{
				LocalObjectReference: corev1.LocalObjectReference{Name: restoreScriptCMName(h, opts)},
				DefaultMode:          &mode,
			},
		},
	})
	mounts = append(mounts, k8sbuild.ReadOnlyMount("restore-script", "/scripts"))

	env := []corev1.EnvVar{
		{Name: "RESTORE_PATH", Value: dest},
		{Name: "RESTORE_SHARD", Value: fmt.Sprintf("%d", shard)},
		{Name: "RESTORE_REPLICA", Value: fmt.Sprintf("%d", replica)},
		{Name: jobEnvInstance, Value: h.Instance()},
		{Name: jobEnvNamespace, Value: h.Namespace()},
		{Name: "RESTORE_KIND", Value: kind},
		{Name: "INCLUDE_WAL", Value: includeWal},
		{Name: "RESTORE_POD", Value: podName},
	}
	if archive != "" {
		env = append(env, corev1.EnvVar{Name: "ARCHIVE_NAME", Value: archive})
	}
	vols, mounts, env, err := appendTrustBundle(ctx, m.Client, h, vols, mounts, env)
	if err != nil {
		return nil, err
	}

	ttl := jobs.TTLAfterFinished
	backoff := int32(1)
	podSpec := k8sbuild.OnFailurePodSpec(jobs.ServiceAccountName(h.Object), []corev1.Container{{
		Name:         "restore",
		Image:        image,
		Command:      tt.ShellFileCommand("/scripts/restore.sh", tt.RestoreScript()),
		Env:          env,
		EnvFrom:      []corev1.EnvFromSource{{SecretRef: &corev1.SecretEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: secret}}}},
		VolumeMounts: mounts,
	}}, vols)
	placement.ApplyOpsJob(&podSpec, h.Plat)

	job := &batchv1.Job{
		ObjectMeta: k8sbuild.ObjectMeta(name, h.Namespace(), jobs.Labels(h, "restore")),
		Spec: batchv1.JobSpec{
			BackoffLimit:            &backoff,
			TTLSecondsAfterFinished: &ttl,
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: jobs.Labels(h, "restore")},
				Spec:       podSpec,
			},
		},
	}
	owner := opts.owner(h)
	if err := controllerutil.SetControllerReference(owner, job, m.Scheme); err != nil {
		return nil, err
	}
	return job, nil
}
