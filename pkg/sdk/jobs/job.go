package jobs

import (
	"fmt"
	"strings"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/k8sbuild"
	"tarantool-operator/pkg/sdk/k8scheck"
	sdknaming "tarantool-operator/pkg/sdk/naming"
	"tarantool-operator/pkg/sdk/placement"
	"tarantool-operator/pkg/sdk/platform"
	"tarantool-operator/pkg/sdk/tt"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload/meta"
)

const (
	// TTLAfterFinished keeps finished Jobs briefly so controllers can observe
	// .status.succeeded before the TTL controller deletes them (TTL=0 races
	// with reconcile and recreates rebalance/discover Jobs forever).
	TTLAfterFinished int32 = 120
	tlsVolumeName          = "tarantool-tls"
)

// AnnotationJobsServiceAccount is the platform jobs ServiceAccount override on cluster CRs.
const AnnotationJobsServiceAccount = platform.AnnJobsServiceAccount

// ServiceAccountName resolves the SA used by ops Jobs from CR annotations.
func ServiceAccountName(obj client.Object) string {
	return ServiceAccountNameWithDomain(obj, "")
}

// ServiceAccountNameWithDomain reads the platform jobs SA annotation (domain arg ignored, legacy compat).
func ServiceAccountNameWithDomain(obj client.Object, _ string) string {
	if obj == nil {
		return defaultJobsSA(obj)
	}
	ann := obj.GetAnnotations()
	if ann == nil {
		return defaultJobsSA(obj)
	}
	if v := ann[platform.AnnJobsServiceAccount]; v != "" {
		return v
	}
	for k, v := range ann {
		if strings.HasSuffix(k, "/jobs-serviceaccount") && v != "" {
			return v
		}
	}
	return defaultJobsSA(obj)
}

func defaultJobsSA(obj client.Object) string {
	if obj != nil && obj.GetName() != "" {
		return obj.GetName() + "-jobs"
	}
	return "tarantool-jobs"
}

// Labels returns standard labels for an ops Job.
func Labels(h *cluster.Handle, jobKind string) map[string]string {
	ls := h.Labels
	if ls.AppNameKey == "" {
		ls = meta.DefaultLabelScheme()
	}
	return map[string]string{
		ls.AppNameKey:   ls.AppNameVal,
		ls.InstanceKey:  h.Instance(),
		platform.AnnJob: jobKind,
	}
}

const (
	envTTSSLCA   = "TT_SSL_CA"
	envTTSSLCert = "TT_SSL_CERT"
	envTTSSLKey  = "TT_SSL_KEY"
)

// CredentialEnv returns env vars from the credentials Secret (+ TLS paths when enabled).
func CredentialEnv(h *cluster.Handle) []corev1.EnvVar {
	sec := sdknaming.CredentialsSecretName(h.Instance())
	env := []corev1.EnvVar{
		secretEnv("ROUTER_URI", sec, "routerUri"),
		secretEnv("TT_USER", sec, "username"),
		secretEnv("TT_PASSWORD", sec, "password"),
		{Name: "ATTEMPTS", Value: "30"},
		{Name: "TIMEOUT", Value: "60"},
		{Name: "SLEEP_SEC", Value: "10"},
	}
	if tlsWanted(h.Plat) {
		mount := tlsMountPath(h.Plat)
		env = append(env,
			corev1.EnvVar{Name: envTTSSLCA, Value: mount + "/ca.crt"},
			corev1.EnvVar{Name: envTTSSLCert, Value: mount + "/tls.crt"},
			corev1.EnvVar{Name: envTTSSLKey, Value: mount + "/tls.key"},
		)
	}
	return env
}

func tlsWanted(plat sdktypes.PlatformSpec) bool {
	if strings.TrimSpace(plat.TLS.ExistingSecret) != "" {
		return true
	}
	return plat.TLS.Enabled
}

func tlsSecretName(h *cluster.Handle) string {
	if byo := strings.TrimSpace(h.Plat.TLS.ExistingSecret); byo != "" {
		return byo
	}
	return sdknaming.TLSCertificateSecretName(h.Instance())
}

func tlsMountPath(plat sdktypes.PlatformSpec) string {
	if p := strings.TrimSpace(plat.TLS.MountPath); p != "" {
		return p
	}
	return tt.DefaultTLSMountPath
}

// PodMemberVolumes mounts PVCs for a storage pod (claim data-{podName}, legacy mount paths).
func PodMemberVolumes(podName string, shard, replica int, withWAL bool) ([]corev1.Volume, []corev1.VolumeMount) {
	vols, mounts := podPVCVolume("data", podName, shard, replica)
	if withWAL {
		wVols, wMounts := podPVCVolume("wal", podName, shard, replica)
		vols = append(vols, wVols...)
		mounts = append(mounts, wMounts...)
	}
	return vols, mounts
}

func podPVCVolume(kind, podName string, shard, replica int) ([]corev1.Volume, []corev1.VolumeMount) {
	claim := kind + "-" + podName
	volName := kind
	return []corev1.Volume{{
			Name: volName,
			VolumeSource: corev1.VolumeSource{
				PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: claim},
			},
		}}, []corev1.VolumeMount{{
			Name: volName, MountPath: fmt.Sprintf("/mnt/storage-%d-%d/%s", shard, replica, kind),
		}}
}

func secretEnv(name, secret, key string) corev1.EnvVar {
	return corev1.EnvVar{
		Name: name,
		ValueFrom: &corev1.EnvVarSource{
			SecretKeyRef: &corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: secret},
				Key:                  key,
			},
		},
	}
}

// AppendOpsTLS mounts the server TLS Secret and appends TT_SSL_* env when enabled.
// Safe to call when TLS is off (returns inputs unchanged). CredentialEnv already sets
// TT_SSL_* for NewTTJob; use this for CronJobs/Jobs that build env themselves.
func AppendOpsTLS(
	h *cluster.Handle,
	vols []corev1.Volume,
	mounts []corev1.VolumeMount,
	env []corev1.EnvVar,
) ([]corev1.Volume, []corev1.VolumeMount, []corev1.EnvVar) {
	if !tlsWanted(h.Plat) {
		return vols, mounts, env
	}
	mount := tlsMountPath(h.Plat)
	vols = append(vols, corev1.Volume{
		Name: tlsVolumeName,
		VolumeSource: corev1.VolumeSource{
			Secret: &corev1.SecretVolumeSource{SecretName: tlsSecretName(h)},
		},
	})
	mounts = append(mounts, k8sbuild.ReadOnlyMount(tlsVolumeName, mount))
	if !hasEnv(env, envTTSSLCA) {
		env = append(env,
			corev1.EnvVar{Name: envTTSSLCA, Value: mount + "/ca.crt"},
			corev1.EnvVar{Name: envTTSSLCert, Value: mount + "/tls.crt"},
			corev1.EnvVar{Name: envTTSSLKey, Value: mount + "/tls.key"},
		)
	}
	// Member Jobs spawned by backup orchestrate need the Secret name to mount TLS.
	if !hasEnv(env, "TLS_SECRET") {
		env = append(env, corev1.EnvVar{Name: "TLS_SECRET", Value: tlsSecretName(h)})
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

// NewTTJob builds a one-shot Job with ROUTER_URI from credentials Secret.
// When TLS is enabled on PlatformSpec, mounts the TLS Secret and sets TT_SSL_* for scripts.
func NewTTJob(
	h *cluster.Handle,
	scheme *runtime.Scheme,
	name, image, jobKind, script string,
) (*batchv1.Job, error) {
	vols, mounts, _ := AppendOpsTLS(h, nil, nil, nil)
	pod := k8sbuild.NeverRestartPodSpec(
		ServiceAccountName(h.Object),
		[]corev1.Container{{
			Name:         jobKind,
			Image:        image,
			Command:      tt.ShellInlineEvalCommand(script),
			Env:          CredentialEnv(h),
			VolumeMounts: mounts,
		}},
		vols,
	)
	placement.ApplyOpsJob(&pod, h.Plat)
	job := &batchv1.Job{
		ObjectMeta: k8sbuild.ObjectMeta(name, h.Namespace(), Labels(h, jobKind)),
		Spec:       k8sbuild.OneShotJobSpec(2, TTLAfterFinished, pod),
	}
	if err := controllerutil.SetControllerReference(h.Object, job, scheme); err != nil {
		return nil, err
	}
	if err := k8scheck.Job(job); err != nil {
		return nil, err
	}
	return job, nil
}
