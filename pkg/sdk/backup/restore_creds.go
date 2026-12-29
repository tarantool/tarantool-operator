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
	"tarantool-operator/pkg/sdk/k8scheck"
	sdknaming "tarantool-operator/pkg/sdk/naming"
	"tarantool-operator/pkg/sdk/placement"
	"tarantool-operator/pkg/sdk/tt"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

const labelRestoreCredsJob = "restore-creds"

// ReconcileRestoreCreds forces Secret passwords into box after S3 restore
// (snapshot keeps donor hashes; create-from-restore uses new Secrets).
func ReconcileRestoreCreds(ctx context.Context, c client.Client, scheme *runtime.Scheme, h *cluster.Handle, image string) (bool, error) {
	return ReconcileRestoreCredsOpts(ctx, c, scheme, h, image, RestoreOptions{})
}

// ReconcileRestoreCredsOpts runs restore-creds with optional ops CR owner / status-only tracking.
func ReconcileRestoreCredsOpts(ctx context.Context, c client.Client, scheme *runtime.Scheme, h *cluster.Handle, image string, opts RestoreOptions) (bool, error) {
	fp := restoreCredsFingerprint(h, opts)
	if fp == "" || restoreCredsAlreadyDone(h, opts, fp) {
		return false, nil
	}
	if strings.TrimSpace(image) == "" {
		return false, fmt.Errorf("jobs image required for restore-creds")
	}

	jobName := restoreCredsJobName(h, opts)
	if err := cleanupStaleRestoreCredsJobs(ctx, c, h, jobName); err != nil {
		return false, err
	}
	if waiting, err := restoreCredsWaitBootstrapPod(ctx, c, h); err != nil || waiting {
		return waiting, err
	}
	return reconcileExistingRestoreCredsJob(ctx, c, scheme, h, jobName, image, fp, opts)
}

func restoreCredsFingerprint(h *cluster.Handle, opts RestoreOptions) string {
	if opts.StatusOnly {
		return strings.TrimSpace(opts.AppliedFingerprint)
	}
	if a := h.Object.GetAnnotations(); a != nil {
		return a[AnnotationRestoreDone]
	}
	return ""
}

func restoreCredsAlreadyDone(h *cluster.Handle, opts RestoreOptions, fp string) bool {
	if opts.StatusOnly {
		return strings.TrimSpace(opts.CredsAppliedFP) == fp
	}
	if a := h.Object.GetAnnotations(); a != nil {
		return a[AnnotationRestoreCredsDone] == fp
	}
	return false
}

func restoreCredsJobName(h *cluster.Handle, opts RestoreOptions) string {
	if opts.JobPrefix != "" {
		return opts.JobPrefix + "-creds"
	}
	return fmt.Sprintf("%s-restore-creds-%d", h.Name(), h.Object.GetGeneration())
}

func restoreCredsWaitBootstrapPod(ctx context.Context, c client.Client, h *cluster.Handle) (bool, error) {
	pod := &corev1.Pod{}
	err := c.Get(ctx, types.NamespacedName{Namespace: h.Namespace(), Name: BootstrapStoragePod(h)}, pod)
	if apierrors.IsNotFound(err) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if pod.Status.Phase != corev1.PodRunning {
		return true, nil
	}
	return false, nil
}

func reconcileExistingRestoreCredsJob(
	ctx context.Context,
	c client.Client,
	scheme *runtime.Scheme,
	h *cluster.Handle,
	jobName, image, fp string,
	opts RestoreOptions,
) (bool, error) {
	job := &batchv1.Job{}
	key := types.NamespacedName{Namespace: h.Namespace(), Name: jobName}
	err := c.Get(ctx, key, job)
	if apierrors.IsNotFound(err) {
		return true, createRestoreCredsJob(ctx, c, scheme, h, jobName, image, opts)
	}
	if err != nil {
		return false, err
	}
	if job.Status.Succeeded > 0 {
		if !opts.StatusOnly {
			if err := patchAnnotation(ctx, c, h.Object, AnnotationRestoreCredsDone, fp); err != nil {
				return false, err
			}
		}
		return false, nil
	}
	if job.Status.Failed > 0 {
		propagation := metav1.DeletePropagationBackground
		if err := c.Delete(ctx, job, &client.DeleteOptions{PropagationPolicy: &propagation}); err != nil && !apierrors.IsNotFound(err) {
			return false, err
		}
		return true, createRestoreCredsJob(ctx, c, scheme, h, jobName, image, opts)
	}
	return true, nil
}

func createRestoreCredsJob(ctx context.Context, c client.Client, scheme *runtime.Scheme, h *cluster.Handle, jobName, image string, opts RestoreOptions) error {
	script := tt.RestoreCredsScript()
	sec := sdknaming.CredentialsSecretName(h.Instance())
	vols, mounts, env := appendOpsTLS(h, nil, nil, credentialEnv(sec, h.Plat))
	pod := k8sbuild.NeverRestartPodSpec(
		jobs.ServiceAccountName(h.Object),
		[]corev1.Container{{
			Name:         labelRestoreCredsJob,
			Image:        image,
			Command:      tt.ShellInlineEvalCommand(script),
			Env:          env,
			VolumeMounts: mounts,
		}},
		vols,
	)
	placement.ApplyOpsJob(&pod, h.Plat)

	clientUser := strings.TrimSpace(h.Plat.Credentials.ClientUser)
	if clientUser == "" {
		clientUser = "client"
	}
	extraParts := make([]string, 0, len(h.Plat.Credentials.ExtraUsers))
	for _, u := range h.Plat.Credentials.ExtraUsers {
		if u.Name == "" || u.Name == clientUser || u.Name == "admin" {
			continue
		}
		if u.PasswordSecretName == "" && u.PasswordEnv == "" && u.PasswordContextKey == "" {
			continue
		}
		envName := credentialEnvName(u)
		if envName == "" {
			continue
		}
		extraParts = append(extraParts, u.Name+"="+envName)
	}
	extra := strings.Join(extraParts, " ")
	for i := range pod.Containers {
		pod.Containers[i].Env = append(pod.Containers[i].Env,
			corev1.EnvVar{Name: jobEnvInstance, Value: h.Instance()},
			corev1.EnvVar{Name: jobEnvStoragePod, Value: BootstrapStoragePod(h)},
			corev1.EnvVar{Name: jobEnvNamespace, Value: h.Namespace()},
			corev1.EnvVar{Name: "CLIENT_USER", Value: clientUser},
			corev1.EnvVar{Name: "EXTRA_USER_BINDINGS", Value: extra},
		)
	}

	job := &batchv1.Job{
		ObjectMeta: k8sbuild.ObjectMeta(jobName, h.Namespace(), jobs.Labels(h, labelRestoreCredsJob)),
		Spec:       k8sbuild.OneShotJobSpec(2, jobs.TTLAfterFinished, pod),
	}
	owner := opts.owner(h)
	if err := controllerutil.SetControllerReference(owner, job, scheme); err != nil {
		return err
	}
	if err := k8scheck.Job(job); err != nil {
		return err
	}
	return c.Create(ctx, job)
}

func credentialEnv(secretName string, plat sdktypes.PlatformSpec) []corev1.EnvVar {
	_ = plat
	return []corev1.EnvVar{
		{
			Name: "ROUTER_URI",
			ValueFrom: &corev1.EnvVarSource{
				SecretKeyRef: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: secretName},
					Key:                  "routerUri",
				},
			},
		},
		{
			Name: jobEnvTTUser,
			ValueFrom: &corev1.EnvVarSource{
				SecretKeyRef: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: secretName},
					Key:                  secretKeyUsername,
				},
			},
		},
		{
			Name: jobEnvTTPassword,
			ValueFrom: &corev1.EnvVarSource{
				SecretKeyRef: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: secretName},
					Key:                  secretKeyPassword,
				},
			},
		},
		{Name: "ATTEMPTS", Value: "30"},
		{Name: "TIMEOUT", Value: "60"},
		{Name: "SLEEP_SEC", Value: "10"},
	}
}

func credentialEnvName(u sdktypes.CredentialUser) string {
	if u.PasswordEnv != "" {
		return u.PasswordEnv
	}
	if u.PasswordContextKey != "" {
		return strings.ToUpper(strings.ReplaceAll(u.PasswordContextKey, "-", "_"))
	}
	if u.Name == "" {
		return ""
	}
	// Match cntdb/config.extraUserCredEnv naming for restore-creds script bindings.
	return "TT_EXTRA_USER_" + strings.ToUpper(strings.ReplaceAll(u.Name, "-", "_")) + "_CRED"
}

func cleanupStaleRestoreCredsJobs(ctx context.Context, c client.Client, h *cluster.Handle, keepName string) error {
	match := map[string]string{jobLabelKey: labelRestoreCredsJob}
	if h.Labels.InstanceKey != "" {
		match[h.Labels.InstanceKey] = h.Instance()
	}
	var list batchv1.JobList
	if err := c.List(ctx, &list, client.InNamespace(h.Namespace()), client.MatchingLabels(match)); err != nil {
		return err
	}
	propagation := metav1.DeletePropagationBackground
	for i := range list.Items {
		j := &list.Items[i]
		if j.Name == keepName {
			continue
		}
		if err := c.Delete(ctx, j, &client.DeleteOptions{PropagationPolicy: &propagation}); err != nil && !apierrors.IsNotFound(err) {
			return err
		}
	}
	return nil
}
