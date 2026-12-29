// Package file implements CE+EE config delivery via Kubernetes Secret (config.yaml).
package file

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	"tarantool-operator/pkg/sdk/config/delivery"
)

// Publisher writes config into a Kubernetes Secret.
type Publisher struct {
	Client     client.Client
	Scheme     *runtime.Scheme
	Owner      metav1.Object
	SecretName string
	Namespace  string
}

func (p *Publisher) Publish(ctx context.Context, doc delivery.Document) error {
	return PublishSecret(ctx, p.Client, p.Scheme, p.Owner, p.SecretName, p.Namespace, doc.YAML)
}

// PublishSecret writes config.yaml into a Kubernetes Secret (CE file mode).
func PublishSecret(
	ctx context.Context,
	c client.Client,
	scheme *runtime.Scheme,
	owner metav1.Object,
	secretName, namespace string,
	yaml []byte,
) error {
	if secretName == "" {
		return fmt.Errorf("file publish: secret name required")
	}
	sec := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      secretName,
			Namespace: namespace,
		},
	}
	_, err := controllerutil.CreateOrUpdate(ctx, c, sec, func() error {
		if owner != nil && scheme != nil {
			if err := controllerutil.SetControllerReference(owner, sec, scheme); err != nil {
				return err
			}
		}
		if sec.Data == nil {
			sec.Data = map[string][]byte{}
		}
		sec.Data["config.yaml"] = yaml
		return nil
	})
	return err
}
