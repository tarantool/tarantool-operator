package workload

import (
	"context"
	"fmt"
	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/workload/meta"

	policyv1 "k8s.io/api/policy/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

// ReconcilePDBs ensures PodDisruptionBudgets for storage and router.
func (r *Reconciler) ReconcilePDBs(ctx context.Context, h *cluster.Handle) error {
	instance := ClusterInstance(h)
	minAvail := intstr.FromInt(1)
	if err := r.ensurePDB(ctx, h, fmt.Sprintf("%s-storage-pdb", instance), map[string]string{
		meta.AppNameKey:  meta.AppNameVal,
		meta.InstanceKey: instance,
		LabelRole:        RoleStorage,
	}, minAvail); err != nil {
		return err
	}
	_, _, routerOn := routerDesired(h)
	if routerOn {
		if err := r.ensurePDB(ctx, h, fmt.Sprintf("%s-router-pdb", instance), map[string]string{
			meta.AppNameKey:  meta.AppNameVal,
			meta.InstanceKey: instance,
			LabelRole:        RoleRouter,
		}, minAvail); err != nil {
			return err
		}
	}
	return nil
}

func (r *Reconciler) ensurePDB(
	ctx context.Context,
	h *cluster.Handle,
	name string,
	selector map[string]string,
	minAvailable intstr.IntOrString,
) error {
	pdb := &policyv1.PodDisruptionBudget{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: h.Namespace()},
	}
	_, err := controllerutil.CreateOrUpdate(ctx, r.Client, pdb, func() error {
		if err := controllerutil.SetControllerReference(h.Object, pdb, r.Scheme); err != nil {
			return err
		}
		pdb.Labels = selector
		pdb.Spec.MinAvailable = &minAvailable
		pdb.Spec.Selector = &metav1.LabelSelector{MatchLabels: selector}
		return nil
	})
	if err != nil && !apierrors.IsAlreadyExists(err) {
		return err
	}
	return nil
}
