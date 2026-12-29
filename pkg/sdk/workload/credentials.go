package workload

import (
	"context"
	"fmt"
	"tarantool-operator/pkg/sdk/cluster"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	"tarantool-operator/pkg/sdk/config"
	sdknaming "tarantool-operator/pkg/sdk/naming"
	"tarantool-operator/pkg/sdk/tt"
)

// CredentialsSecretName is the Secret holding client user/password for Jobs.
func CredentialsSecretName(h *cluster.Handle) string {
	return sdknaming.CredentialsSecretName(h.Instance())
}

// ReconcileCredentials ensures an owned Secret for tt Jobs from passwordSecretRef.
func (r *Reconciler) ReconcileCredentials(ctx context.Context, h *cluster.Handle) error {
	user := tt.ClientUserName(h.Plat.Credentials)
	pass, err := ResolveClientPassword(ctx, r.Client, h)
	if err != nil {
		return err
	}
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      CredentialsSecretName(h),
			Namespace: h.Namespace(),
		},
	}
	_, err = controllerutil.CreateOrUpdate(ctx, r.Client, secret, func() error {
		if err := controllerutil.SetControllerReference(h.Object, secret, r.Scheme); err != nil {
			return err
		}
		secret.Labels = baseLabels(h.Instance(), "credentials")
		if secret.Data == nil {
			secret.Data = map[string][]byte{}
		}
		secret.Type = corev1.SecretTypeOpaque
		secret.Data["username"] = []byte(user)
		secret.Data["password"] = []byte(pass)
		secret.Data["routerUri"] = []byte(tt.RouterURI(user, pass, h.Namespace()))
		return nil
	})
	if err != nil {
		// Avoid wrapping client err: some APIs embed the Secret (with password) in the message.
		return fmt.Errorf("ensure credentials secret %s/%s", h.Namespace(), CredentialsSecretName(h))
	}
	return nil
}

// ResolveClientPassword loads the password from Spec.passwordSecretRef.
func ResolveClientPassword(ctx context.Context, c client.Client, h *cluster.Handle) (string, error) {
	return config.ResolveClientPassword(ctx, c, h)
}
