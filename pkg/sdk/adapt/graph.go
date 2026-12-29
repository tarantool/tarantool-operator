package adapt

import (
	"context"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// TtClusterIndexField is the field index name for TtReplicaset.spec.clusterName.
const TtClusterIndexField = "spec.clusterName"

// OptionalGet loads obj when present; NotFound is treated as success.
func OptionalGet(ctx context.Context, c client.Client, ns, name string, obj client.Object) error {
	err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: name}, obj)
	if apierrors.IsNotFound(err) {
		return nil
	}
	return err
}

// ListByClusterName filters a namespace list to objects whose clusterName matches.
func ListByClusterName[T any, PT *T, L client.ObjectList](
	ctx context.Context,
	c client.Client,
	ns, clusterName string,
	list L,
	items func(L) []T,
	clusterNameOf func(PT) string,
) ([]*T, error) {
	if err := c.List(ctx, list, client.InNamespace(ns)); err != nil {
		return nil, err
	}
	var out []*T
	for i := range items(list) {
		item := items(list)[i]
		p := PT(&item)
		if strings.TrimSpace(clusterNameOf(p)) == clusterName {
			cp := item
			out = append(out, &cp)
		}
	}
	return out, nil
}
