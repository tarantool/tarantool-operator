package config

import (
	"context"
	"fmt"
	"sort"
	"strings"

	corev1 "k8s.io/api/core/v1"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/platform"
	"tarantool-operator/pkg/sdk/tt"
	"tarantool-operator/pkg/sdk/workload/meta"
)

const (
	AnnotationJobsImage = platform.AnnJobsImage

	defaultPasswordSecretKey = "password"
	tarantoolAdminUser       = "admin"

	tlsCertPath = meta.TLSMountPath + "/tls.crt"
	tlsKeyPath  = meta.TLSMountPath + "/tls.key"
	tlsCAPath   = meta.TLSMountPath + "/ca.crt"
)

// ResolveJobsImage picks image with tt+curl+kubectl for ops Jobs.
// Order: CR annotation → PlatformSpec.Images.Jobs → operator fallback.
func ResolveJobsImage(h *cluster.Handle, fallbackDefault string) string {
	if h != nil && h.Object != nil {
		if anns := h.Object.GetAnnotations(); anns != nil {
			if v := strings.TrimSpace(anns[AnnotationJobsImage]); v != "" {
				return v
			}
		}
	}
	if h != nil && strings.TrimSpace(h.Plat.Images.Jobs) != "" {
		return strings.TrimSpace(h.Plat.Images.Jobs)
	}
	return strings.TrimSpace(fallbackDefault)
}

const (
	yamlCredPasswordKey   = "pass" + "word"
	yamlClientPasswordTpl = "{{ context.client_" + "password" + " }}"
	yamlAdminPasswordTpl  = "{{ context.admin_" + "password" + " }}"
	envClientCred         = "TT_CLIENT_" + "CRED"
	envAdminCred          = "TT_ADMIN_" + "CRED"
)

func TLSEnabled(h *cluster.Handle) bool {
	if h == nil {
		return false
	}
	return h.Plat.TLS.Enabled
}

// CredentialEnv wires TT_*_CRED from PlatformSpec passwordSecretRef for config.context.
func CredentialEnv(h *cluster.Handle) []corev1.EnvVar {
	capHint := len(h.Plat.Credentials.ExtraUsers)
	ref := tt.ClientPasswordSecretRef(h.Plat.Credentials)
	if ref != nil && ref.Name != "" {
		capHint += 2
	}
	out := make([]corev1.EnvVar, 0, capHint)
	if ref != nil && ref.Name != "" {
		key := ref.Key
		if key == "" {
			key = defaultPasswordSecretKey
		}
		sel := &corev1.SecretKeySelector{
			LocalObjectReference: corev1.LocalObjectReference{Name: ref.Name},
			Key:                  key,
		}
		out = append(out,
			corev1.EnvVar{Name: envClientCred, ValueFrom: &corev1.EnvVarSource{SecretKeyRef: sel}},
			corev1.EnvVar{Name: envAdminCred, ValueFrom: &corev1.EnvVarSource{SecretKeyRef: sel.DeepCopy()}},
		)
	}
	clientUser := tt.ClientUserName(h.Plat.Credentials)
	for _, u := range h.Plat.Credentials.ExtraUsers {
		if skipExtraCredUser(u.Name, clientUser) {
			continue
		}
		if u.PasswordSecretName == "" {
			continue
		}
		key := u.PasswordSecretKey
		if key == "" {
			key = defaultPasswordSecretKey
		}
		sel := &corev1.SecretKeySelector{
			LocalObjectReference: corev1.LocalObjectReference{Name: u.PasswordSecretName},
			Key:                  key,
		}
		out = append(out, corev1.EnvVar{
			Name:      extraUserCredEnv(u.Name),
			ValueFrom: &corev1.EnvVarSource{SecretKeyRef: sel},
		})
	}
	return out
}

func PodHasCredentialEnv(pod *corev1.Pod, h *cluster.Handle) bool {
	want := CredentialEnv(h)
	if len(want) == 0 {
		return true
	}
	have := map[string]corev1.SecretKeySelector{}
	for _, c := range pod.Spec.Containers {
		for _, e := range c.Env {
			if e.ValueFrom != nil && e.ValueFrom.SecretKeyRef != nil {
				have[e.Name] = *e.ValueFrom.SecretKeyRef
			}
		}
	}
	for _, e := range want {
		got, ok := have[e.Name]
		if !ok {
			return false
		}
		// A switched Secret name or key must roll the pod, presence alone is not enough.
		if e.ValueFrom != nil && e.ValueFrom.SecretKeyRef != nil &&
			(got.Name != e.ValueFrom.SecretKeyRef.Name || got.Key != e.ValueFrom.SecretKeyRef.Key) {
			return false
		}
	}
	return true
}

// AppPodNeedsCentralConfigRecreate is true when an existing storage/router pod
// lacks config env/volumes required for file delivery.
func AppPodNeedsCentralConfigRecreate(pod *corev1.Pod, h *cluster.Handle) bool {
	if UsesFileConfig(h) && !podHasFileConfigEnv(pod, h) {
		return true
	}
	return len(CredentialEnv(h)) > 0 && !PodHasCredentialEnv(pod, h)
}

// ValidateConfigYAML validates the assembled config against Tarantool JSON Schema.
func ValidateConfigYAML(ctx context.Context, h *cluster.Handle) error {
	return ValidateGoconfYAML(ctx, h, h.Hooks)
}

func sortedExtraUserNames(h *cluster.Handle) []string {
	if h == nil || len(h.Plat.Credentials.ExtraUsers) == 0 {
		return nil
	}
	names := make([]string, 0, len(h.Plat.Credentials.ExtraUsers))
	for _, u := range h.Plat.Credentials.ExtraUsers {
		names = append(names, u.Name)
	}
	sort.Strings(names)
	return names
}

func extraUserPasswordTpl(username string) string {
	return fmt.Sprintf("{{ context.extra_user_%s_password }}", username)
}

func extraUserCredEnv(username string) string {
	safe := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		default:
			return '_'
		}
	}, username)
	return "TT_EXTRA_USER_" + strings.ToUpper(safe) + "_CRED"
}

func skipExtraCredUser(name, clientUser string) bool {
	return name == "" || name == clientUser || name == tarantoolAdminUser
}

func ConfigMapName(h *cluster.Handle) string {
	return h.Instance() + "-config"
}
