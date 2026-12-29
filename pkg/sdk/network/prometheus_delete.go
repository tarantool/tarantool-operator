package network

import (
	"context"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"tarantool-operator/pkg/sdk/cluster"
)

func operatorGVK(gvr schema.GroupVersionResource, kind string) schema.GroupVersionKind {
	return schema.GroupVersionKind{
		Group:   gvr.Group,
		Version: gvr.Version,
		Kind:    kind,
	}
}

func deleteOwnedPrometheusCR(
	ctx context.Context,
	c client.Client,
	h *cluster.Handle,
	gvk schema.GroupVersionKind,
	name string,
) error {
	obj := &unstructured.Unstructured{}
	obj.SetGroupVersionKind(gvk)
	key := types.NamespacedName{Namespace: h.Namespace(), Name: name}
	if err := c.Get(ctx, key, obj); err != nil {
		if prometheusCRDUnavailable(err) {
			return nil
		}
		return err
	}
	owner := metav1.GetControllerOf(obj)
	if owner == nil || owner.UID != h.Object.GetUID() {
		return nil
	}
	if err := c.Delete(ctx, obj); err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	return nil
}
