package workload

import (
	"context"
	"fmt"
	"sort"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/k8sbuild"
	"tarantool-operator/pkg/sdk/k8scheck"
	sdknaming "tarantool-operator/pkg/sdk/naming"
	"tarantool-operator/pkg/sdk/workload/meta"
)

const dataMountPath = "/data"

// ReplicasetPersistence overrides cluster-default PVC sizing for one replicaset.
type ReplicasetPersistence struct {
	DataSize         string
	DataStorageClass string
	WalEnabled       bool
	WalSize          string
	WalStorageClass  string
}

// ReplicasetWorkload is one TtReplicaset materialization request (Kind-free).
type ReplicasetWorkload struct {
	Cluster     *cluster.Handle
	Owner       client.Object
	Name        string
	Group       string
	Replicas    int32
	Role        string
	Overlay     *corev1.PodTemplateSpec
	Persistence ReplicasetPersistence
}

// ReconcileReplicaset ensures headless Service, PVCs, and Pods for one replicaset CR.
func (r *Reconciler) ReconcileReplicaset(ctx context.Context, rw ReplicasetWorkload) error {
	if r == nil || rw.Cluster == nil || rw.Owner == nil {
		return fmt.Errorf("reconcile replicaset: cluster, owner required")
	}
	if rw.Name == "" || rw.Replicas < 0 {
		return fmt.Errorf("reconcile replicaset: invalid name/replicas")
	}
	if rw.Role == "" {
		rw.Role = RoleStorage
	}
	role := rw.Role
	instance := ClusterInstance(rw.Cluster)
	wantTrust, err := TrustBundleFingerprint(ctx, r.Client, rw.Cluster)
	if err != nil {
		return fmt.Errorf("replicaset %s: trust bundle: %w", rw.Name, err)
	}
	wantFP := r.wantWorkloadsFP(rw.Cluster)

	if err := r.ensureReplicasetHeadless(ctx, rw, instance, role); err != nil {
		return fmt.Errorf("replicaset %s: headless service: %w", rw.Name, err)
	}

	existing, err := r.listReplicasetPods(ctx, rw)
	if err != nil {
		return fmt.Errorf("replicaset %s: list pods: %w", rw.Name, err)
	}
	wanted := map[string]struct{}{}
	ordinals := replicaOrdinals(int(rw.Replicas))
	gate := newRollGate(rw, existing, ordinals)
	for _, ord := range ordinals {
		podName := sdknaming.InstanceName(rw.Name, ord)
		wanted[podName] = struct{}{}
		cached := existing[podName]
		if role == RoleStorage {
			if err := r.ensureReplicasetStoragePVCs(ctx, rw, podName, instance); err != nil {
				return fmt.Errorf("replicaset %s: PVCs for %s: %w", rw.Name, podName, err)
			}
		}
		if err := r.ensureReplicasetPod(ctx, rw, instance, role, ord, podName, cached, wantTrust, wantFP, gate); err != nil {
			return fmt.Errorf("replicaset %s: pod %s: %w", rw.Name, podName, err)
		}
	}
	if err := r.deleteReplicasetOrphans(ctx, rw, role, wanted); err != nil {
		return fmt.Errorf("replicaset %s: surplus pods: %w", rw.Name, err)
	}
	return nil
}

func replicaOrdinals(replicas int) []int {
	if replicas <= 0 {
		return nil
	}
	out := make([]int, replicas)
	for i := 0; i < replicas; i++ {
		out[i] = i
	}
	// Replicas before primary (ordinal 0 last).
	sort.SliceStable(out, func(i, j int) bool {
		if out[i] == 0 {
			return false
		}
		if out[j] == 0 {
			return true
		}
		return out[i] < out[j]
	})
	return out
}

func (r *Reconciler) listReplicasetPods(ctx context.Context, rw ReplicasetWorkload) (map[string]*corev1.Pod, error) {
	var pods corev1.PodList
	if err := r.Client.List(ctx, &pods, client.InNamespace(rw.Cluster.Namespace()), client.MatchingLabels(replicasetPodLabels(rw, ClusterInstance(rw.Cluster)))); err != nil {
		return nil, err
	}
	out := make(map[string]*corev1.Pod, len(pods.Items))
	for i := range pods.Items {
		p := &pods.Items[i]
		out[p.Name] = p
	}
	return out, nil
}

func replicasetPodLabels(rw ReplicasetWorkload, instance string) map[string]string {
	l := podLabels(rw.Cluster, instance, rw.Role)
	l[LabelShard] = rw.Name
	return l
}

func (r *Reconciler) ensureReplicasetHeadless(ctx context.Context, rw ReplicasetWorkload, instance, role string) error {
	if role == RoleRouter && !routerHeadlessEnabled(rw.Cluster) {
		return r.deleteOwnedService(ctx, rw.Cluster, rw.Name)
	}
	if role == RoleStorage && !storageHeadlessEnabled(rw.Cluster) {
		return r.deleteOwnedService(ctx, rw.Cluster, rw.Name)
	}
	labels := map[string]string{
		meta.AppNameKey:  meta.AppNameVal,
		meta.InstanceKey: instance,
		LabelRole:        role,
		LabelShard:       rw.Name,
	}
	anns := map[string]string{}
	if role == RoleStorage {
		anns = storageHeadlessAnnotations(rw.Cluster)
	} else if role == RoleRouter {
		anns = routerHeadlessAnnotations(rw.Cluster)
	}
	return r.ensureHeadlessService(ctx, rw.Cluster, rw.Name, labels, DefaultAppPort, "iproto", true, anns)
}

func (r *Reconciler) ensureReplicasetStoragePVCs(ctx context.Context, rw ReplicasetWorkload, podName, instance string) error {
	dataSize := rw.Persistence.DataSize
	if dataSize == "" {
		dataSize = storageVolumeSize(rw.Cluster)
	}
	dataSC := rw.Persistence.DataStorageClass
	if dataSC == "" {
		dataSC = storageStorageClass(rw.Cluster)
	}
	labels := replicasetPVCLabels(rw, instance, podName)
	if err := r.ensureReplicasetSizedPVC(ctx, rw, dataPVCName(podName), dataSize, dataSC, labels); err != nil {
		return err
	}
	walOn := rw.Persistence.WalEnabled || walEnabled(rw.Cluster)
	if !walOn {
		return nil
	}
	// An explicit WAL setting at any level beats an inherited data setting.
	// Within one kind, the replicaset beats the cluster.
	pp := rw.Cluster.Plat.Persistence
	walSize := firstNonEmpty(rw.Persistence.WalSize, pp.WALSize, rw.Persistence.DataSize, storageVolumeSize(rw.Cluster))
	walSC := firstNonEmpty(rw.Persistence.WalStorageClass, pp.WALStorageClass, rw.Persistence.DataStorageClass, storageStorageClass(rw.Cluster))
	return r.ensureReplicasetSizedPVC(ctx, rw, walPVCName(podName), walSize, walSC, labels)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func (r *Reconciler) ensureReplicasetSizedPVC(
	ctx context.Context,
	rw ReplicasetWorkload,
	name, size, storageClass string,
	labels map[string]string,
) error {
	spec, err := pvcSpecForSize(size, storageClass)
	if err != nil {
		return err
	}
	key := types.NamespacedName{Namespace: rw.Cluster.Namespace(), Name: name}
	pvc := &corev1.PersistentVolumeClaim{}
	if err := r.Client.Get(ctx, key, pvc); err == nil {
		if pvcUnusable(pvc) {
			return fmt.Errorf("pvc %s is unusable (phase=%s)", name, pvc.Status.Phase)
		}
		return nil
	} else if !apierrors.IsNotFound(err) {
		return err
	}
	pvc = &corev1.PersistentVolumeClaim{
		ObjectMeta: k8sbuild.ObjectMeta(name, rw.Cluster.Namespace(), labels),
		Spec:       spec,
	}
	if err := controllerutil.SetControllerReference(rw.Owner, pvc, r.Scheme); err != nil {
		return err
	}
	if err := k8scheck.PVC(pvc); err != nil {
		return err
	}
	return r.Client.Create(ctx, pvc)
}

func replicasetPVCLabels(rw ReplicasetWorkload, instance, podName string) map[string]string {
	l := podLabels(rw.Cluster, instance, RoleStorage)
	l[LabelShard] = rw.Name
	l[LabelReplica] = podName
	return l
}

func dataPVCName(podName string) string { return "data-" + podName }
func walPVCName(podName string) string  { return "wal-" + podName }

func (r *Reconciler) ensureReplicasetPod(
	ctx context.Context,
	rw ReplicasetWorkload,
	instance, role string,
	ordinal int,
	podName string,
	cached *corev1.Pod,
	wantTrust, wantFP string,
	gate *rollGate,
) error {
	allowDelete := r.deleteAllowance(gate, podName)
	labels := replicasetPodLabels(rw, instance)
	labels[LabelReplica] = fmt.Sprintf("%d", ordinal)
	if role == RoleStorage {
		labels[meta.LabelVShardRole] = DesignatedRoleLabel(ordinal)
	}
	headless := rw.Name
	wantRes := storageResources(rw.Cluster)
	if role == RoleRouter {
		wantRes = routerResources(rw.Cluster)
	}
	cached, proceed, err := r.ownedPod(ctx, rw, podName, cached)
	if err != nil || !proceed {
		return err
	}
	wantSC := effectiveSecurityContext(rw.Cluster, rw.Overlay)
	wantTmpl := podTemplateHash(rw, role)
	if cached != nil && cached.Annotations[AnnotationPodTemplateHash] != wantTmpl {
		// The overlay or the platform placement changed. Scheduling fields cannot
		// change on a live pod, so the pod is replaced under the delete budget.
		if !allowDelete() {
			return nil
		}
		return deletePodForRecreate(ctx, r.Client, cached, recreateReasonPodTemplate)
	}
	if cached != nil && instanceWorkloadsMatch(cached, wantFP) &&
		labelsMatch(cached.Labels, labels) &&
		!trustBundlePodNeedsRecreate(cached, wantTrust, TrustBundleAutoReload(rw.Cluster)) &&
		!podSecurityContextNeedsRecreate(cached, wantSC) {
		return nil
	}
	existing, err := r.lookupAppPod(ctx, rw.Cluster, podName, podName, headless, cached, wantTrust, wantSC, allowDelete)
	if err != nil {
		return err
	}
	if existing != nil {
		if appPodRecreateReason(existing, rw.Cluster, wantTrust, podName, headless, wantRes, wantSC, r.DefaultInstanceManagerImage) != "" {
			return nil
		}
		// Nothing needs a recreate, so the pod already matches what the
		// fingerprint covers. Stamp it, or every later pass repeats this slow path.
		if err := r.syncInstanceWorkloadsFP(ctx, existing, wantFP); err != nil {
			return err
		}
		return r.syncPodLabels(ctx, existing, labels)
	}
	if cached != nil {
		// lookupAppPod deleted the stale pod. The name stays taken until the pod
		// is gone, so create the replacement on the pass after the deletion event.
		return nil
	}
	return r.createReplicasetPod(ctx, rw, instance, role, ordinal, podName, labels, headless, wantTrust, wantFP)
}

// deleteAllowance returns the check a pod delete must pass: the roll gate and
// the budget. A granted delete marks the pod as down, so no second pod goes
// while the first one is away.
func (r *Reconciler) deleteAllowance(gate *rollGate, podName string) func() bool {
	return func() bool {
		if !gate.allow(podName) {
			r.markWorkloadsIncomplete()
			return false
		}
		if !r.allowPodDelete() {
			return false
		}
		gate.deleted(podName)
		return true
	}
}

// ownedPod finds the pod the replicaset wants under podName. A pod can exist
// without our labels, so the cache is not enough: it is looked up by name
// before anything is created or deleted under that name. proceed is false
// when the pass must stop, because the pod is still terminating.
func (r *Reconciler) ownedPod(ctx context.Context, rw ReplicasetWorkload, podName string, cached *corev1.Pod) (*corev1.Pod, bool, error) {
	if cached == nil {
		got := &corev1.Pod{}
		err := r.Client.Get(ctx, types.NamespacedName{Namespace: rw.Cluster.Namespace(), Name: podName}, got)
		switch {
		case err == nil:
			cached = got
		case !apierrors.IsNotFound(err):
			return nil, false, err
		}
	}
	if cached == nil {
		return nil, true, nil
	}
	if !metav1.IsControlledBy(cached, rw.Owner) {
		return nil, false, fmt.Errorf("pod %s/%s exists and is not controlled by replicaset %s", cached.Namespace, cached.Name, rw.Name)
	}
	if cached.DeletionTimestamp != nil {
		// The old pod is still terminating. Its deletion event requeues the replicaset.
		return nil, false, nil
	}
	return cached, true, nil
}

func (r *Reconciler) createReplicasetPod(
	ctx context.Context,
	rw ReplicasetWorkload,
	_, role string,
	_ int,
	podName string,
	labels map[string]string,
	headless, wantTrust, wantFP string,
) error {
	env, vols, mounts, err := r.replicasetPodEnvAndVolumes(ctx, rw, role, podName, headless)
	if err != nil {
		return err
	}
	wantRes := storageResources(rw.Cluster)
	extrasBase := storageExtras(rw.Cluster)
	if role == RoleRouter {
		wantRes = routerResources(rw.Cluster)
		extrasBase = routerExtras(rw.Cluster)
	}
	app := corev1.Container{
		Name:  containerNameTarantool,
		Image: resolveImage(rw.Cluster),
		Ports: []corev1.ContainerPort{
			{Name: portNameIproto, ContainerPort: DefaultAppPort},
			{Name: portNameMetrics, ContainerPort: DefaultMetricsPort},
		},
		Env:            env,
		Resources:      wantRes,
		VolumeMounts:   mounts,
		ReadinessProbe: k8sbuild.HTTPProbe("/metrics", DefaultMetricsPort, 5, 5),
		LivenessProbe:  k8sbuild.HTTPProbe("/metrics", DefaultMetricsPort, 15, 10),
	}
	if err := applyAppContainerMutator(rw.Cluster, &app, role, podName); err != nil {
		return err
	}
	extras, err := mergePodExtrasMutator(rw.Cluster, role, podName, extrasBase)
	if err != nil {
		return err
	}
	pod := &corev1.Pod{
		ObjectMeta: k8sbuild.ObjectMeta(podName, rw.Cluster.Namespace(), labels),
		Spec:       k8sbuild.AlwaysPodSpec([]corev1.Container{app}, vols),
	}
	applyPodExtras(&pod.Spec, containerNameTarantool, extras, &pod.ObjectMeta)
	// Operator defaults go in first, so the overlay merges on top of them.
	applyScheduling(&pod.Spec, rw.Cluster, role)
	pod.Spec.SecurityContext = appPodSecurityContext(rw.Cluster)
	if role == RoleStorage {
		applyPodTemplateAnnotations(pod, platformAnnotationsForRole(rw.Cluster, RoleStorage))
	} else {
		applyPodTemplateAnnotations(pod, platformAnnotationsForRole(rw.Cluster, RoleRouter))
	}
	if err := ApplyPodTemplateOverlay(pod, rw.Overlay); err != nil {
		return err
	}
	applyConfigRestartAnnotation(pod, rw.Cluster)
	applyTrustBundleAnnotation(pod, wantTrust)
	applyInstanceWorkloadsFP(pod, wantFP)
	if pod.Annotations == nil {
		pod.Annotations = map[string]string{}
	}
	pod.Annotations[AnnotationPodTemplateHash] = podTemplateHash(rw, role)
	pod.Spec.Hostname = podName
	pod.Spec.Subdomain = headless
	applyInstanceManager(pod, r.DefaultInstanceManagerImage)
	applyElectionPreStop(pod, rw.Cluster, role)
	if err := controllerutil.SetControllerReference(rw.Owner, pod, r.Scheme); err != nil {
		return err
	}
	if err := k8scheck.Pod(pod); err != nil {
		return err
	}
	return r.Client.Create(ctx, pod)
}

func (r *Reconciler) replicasetPodEnvAndVolumes(
	ctx context.Context,
	rw ReplicasetWorkload,
	role, podName, headless string,
) ([]corev1.EnvVar, []corev1.Volume, []corev1.VolumeMount, error) {
	var vols []corev1.Volume
	var mounts []corev1.VolumeMount
	env := []corev1.EnvVar{{Name: envTTInstanceName, Value: podName}}

	if role == RoleStorage {
		walDir := dataMountPath
		mounts = []corev1.VolumeMount{{Name: "data", MountPath: dataMountPath}}
		vols = []corev1.Volume{{
			Name: "data",
			VolumeSource: corev1.VolumeSource{
				PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: dataPVCName(podName)},
			},
		}}
		if rw.Persistence.WalEnabled || walEnabled(rw.Cluster) {
			walDir = "/wal"
			mounts = append(mounts, corev1.VolumeMount{Name: "wal", MountPath: "/wal"})
			vols = append(vols, corev1.Volume{
				Name: "wal",
				VolumeSource: corev1.VolumeSource{
					PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: walPVCName(podName)},
				},
			})
		}
		env = append(env,
			corev1.EnvVar{Name: envTTMemtxDir, Value: dataMountPath},
			corev1.EnvVar{Name: envTTWalDir, Value: walDir},
		)
	} else {
		env = append(env, corev1.EnvVar{
			Name:  envTTServiceString,
			Value: fmt.Sprintf("%s:%d", ServiceFQDN(headless, rw.Cluster.Namespace()), DefaultAppPort),
		})
	}
	env = append(env, CredentialEnv(rw.Cluster)...)
	if UsesFileConfig(rw.Cluster) {
		env = append(env, FileConfigEnv(rw.Cluster)...)
		vols = append(vols, FileConfigVolume(rw.Cluster))
		mounts = append(mounts, FileConfigVolumeMount())
	}

	vols, mounts, err := AppendServerTLS(ctx, r.Client, rw.Cluster, vols, mounts)
	if err != nil {
		return nil, nil, nil, err
	}
	vols, mounts, env, err = AppendTrustBundle(ctx, r.Client, rw.Cluster, vols, mounts, env)
	if err != nil {
		return nil, nil, nil, err
	}
	return env, vols, mounts, nil
}

// deleteReplicasetOrphans removes surplus pods of one replicaset. Surplus
// storage pods hold data, so they stay unless AllowStorageScaleDown permits the
// removal. Router pods hold no data and are always removed.
func (r *Reconciler) deleteReplicasetOrphans(ctx context.Context, rw ReplicasetWorkload, role string, wanted map[string]struct{}) error {
	var pods corev1.PodList
	if err := r.Client.List(ctx, &pods, client.InNamespace(rw.Cluster.Namespace()), client.MatchingLabels(map[string]string{
		LabelShard: rw.Name,
	})); err != nil {
		return err
	}
	for i := range pods.Items {
		p := &pods.Items[i]
		if _, ok := wanted[p.Name]; ok {
			continue
		}
		if !metav1.IsControlledBy(p, rw.Owner) {
			continue
		}
		if role == RoleStorage && !AllowStorageScaleDown(rw.Cluster) {
			continue
		}
		if err := r.Client.Delete(ctx, p); err != nil && !apierrors.IsNotFound(err) {
			return err
		}
	}
	return nil
}
