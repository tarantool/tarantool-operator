package multicr

import (
	"context"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// LoadGroupObject loads the product group CR at req. found=false on NotFound (success, no requeue).
func LoadGroupObject(ctx context.Context, c client.Client, req ctrl.Request, obj client.Object) (bool, error) {
	if err := c.Get(ctx, req.NamespacedName, obj); err != nil {
		if apierrors.IsNotFound(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// ReconcileGroup loads obj at req and runs sync when present.
func ReconcileGroup[T client.Object](
	ctx context.Context,
	c client.Client,
	scheme *runtime.Scheme,
	req ctrl.Request,
	obj T,
	sync func(context.Context, client.Client, *runtime.Scheme, ctrl.Request, T) (ctrl.Result, error),
) (ctrl.Result, error) {
	found, err := LoadGroupObject(ctx, c, req, obj)
	if err != nil || !found {
		return ctrl.Result{}, err
	}
	return sync(ctx, c, scheme, req, obj)
}
