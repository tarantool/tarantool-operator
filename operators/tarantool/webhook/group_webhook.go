package webhook

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	admissionv1 "k8s.io/api/admission/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
)

type TarantoolStorageValidator struct {
	Client  client.Reader
	Decoder admission.Decoder
}

func NewTarantoolStorageValidator(c client.Reader, dec admission.Decoder) *TarantoolStorageValidator {
	return &TarantoolStorageValidator{Client: c, Decoder: dec}
}

var _ admission.Handler = &TarantoolStorageValidator{}

func (v *TarantoolStorageValidator) Handle(ctx context.Context, req admission.Request) admission.Response {
	obj := &tarantoolv1alpha1.TarantoolStorage{}
	if err := v.Decoder.Decode(req, obj); err != nil {
		return admission.Errored(http.StatusBadRequest, err)
	}
	clusterName := strings.TrimSpace(obj.Spec.ClusterName)
	if clusterName == "" {
		return admission.Denied("spec.clusterName is required")
	}
	if err := ensureTarantoolClusterExists(ctx, v.Client, obj.Namespace, clusterName); err != nil {
		return admission.Denied(err.Error())
	}
	if req.Operation == admissionv1.Delete {
		if err := denyLastStorageDelete(ctx, v.Client, obj.Namespace, clusterName, obj.Name); err != nil {
			return admission.Denied(err.Error())
		}
	}
	return admission.Allowed("")
}

// TarantoolRoutersValidator rejects routers when TarantoolCluster does not exist.
type TarantoolRoutersValidator struct {
	Client  client.Reader
	Decoder admission.Decoder
}

func NewTarantoolRoutersValidator(c client.Reader, dec admission.Decoder) *TarantoolRoutersValidator {
	return &TarantoolRoutersValidator{Client: c, Decoder: dec}
}

var _ admission.Handler = &TarantoolRoutersValidator{}

func (v *TarantoolRoutersValidator) Handle(ctx context.Context, req admission.Request) admission.Response {
	obj := &tarantoolv1alpha1.TarantoolRouters{}
	if err := v.Decoder.Decode(req, obj); err != nil {
		return admission.Errored(http.StatusBadRequest, err)
	}
	clusterName := strings.TrimSpace(obj.Spec.ClusterName)
	if clusterName == "" {
		return admission.Denied("spec.clusterName is required")
	}
	if err := ensureTarantoolClusterExists(ctx, v.Client, obj.Namespace, clusterName); err != nil {
		return admission.Denied(err.Error())
	}
	return admission.Allowed("")
}

func ensureTarantoolClusterExists(ctx context.Context, c client.Reader, ns, name string) error {
	var cluster tarantoolv1alpha1.TarantoolCluster
	err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: name}, &cluster)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return fmt.Errorf("TarantoolCluster %q not found", name)
		}
		return err
	}
	return nil
}

func denyLastStorageDelete(ctx context.Context, c client.Reader, ns, clusterName, deleting string) error {
	var list tarantoolv1alpha1.TarantoolStorageList
	if err := c.List(ctx, &list, client.InNamespace(ns)); err != nil {
		return err
	}
	var count int
	for i := range list.Items {
		s := list.Items[i]
		if strings.TrimSpace(s.Spec.ClusterName) != clusterName {
			continue
		}
		if s.Name == deleting {
			continue
		}
		count++
	}
	if count == 0 {
		return fmt.Errorf("cannot delete last TarantoolStorage %q for cluster %q", deleting, clusterName)
	}
	return nil
}
