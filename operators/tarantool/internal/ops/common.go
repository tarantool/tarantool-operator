package ops

import (
	"context"
	"fmt"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tarantooladapt "tarantool-operator/operators/tarantool/adapt"
	tarantoolv1alpha1 "tarantool-operator/operators/tarantool/api/v1alpha1"
	sdkadapt "tarantool-operator/pkg/sdk/adapt"
	sdkcluster "tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/platform"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload"
)

// RequeueAfter is the default requeue interval for backup/restore controllers.
const RequeueAfter = 15 * time.Second

// Reconciler holds shared backup/restore controller dependencies.
type Reconciler struct {
	client.Client
	Scheme           *runtime.Scheme
	DefaultJobsImage string
}

// NewReconciler builds shared ops controller dependencies.
func NewReconciler(mgr ctrl.Manager, jobsImage string) Reconciler {
	return Reconciler{
		Client:           mgr.GetClient(),
		Scheme:           mgr.GetScheme(),
		DefaultJobsImage: jobsImage,
	}
}

func (r *Reconciler) LoadHandle(ctx context.Context, clusterName, ns string) (*sdkcluster.Handle, error) {
	_, h, err := tarantooladapt.OpsHandle(ctx, r.Client, ns, clusterName)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, fmt.Errorf("TtCluster %q not found", clusterName)
		}
		return nil, err
	}
	if h == nil {
		return nil, fmt.Errorf("cluster graph incomplete")
	}
	return h, nil
}

// Paused reports whether the cluster or the ops CR itself carries the
// reconciliation pause annotation. A pause must also stop backups and restores:
// a restore deletes pods and rewrites data, so it must not run against a
// cluster that an operator has frozen by hand.
func Paused(h *sdkcluster.Handle, cr client.Object) bool {
	return platform.ReconciliationPaused(h.Object.GetAnnotations()) || platform.ReconciliationPaused(cr.GetAnnotations())
}

func (r *Reconciler) JobsImage(h *sdkcluster.Handle) string {
	return workload.ResolveJobsImage(h, r.DefaultJobsImage)
}

func BackupSpecFromOneShot(b *tarantoolv1alpha1.TarantoolBackup) sdktypes.BackupSpec {
	return sdkadapt.OneShotBackupSpec(b.Spec.Destination, b.Spec.S3SecretRef)
}

func RestoreSpecFromCR(restore *tarantoolv1alpha1.TarantoolRestore) sdktypes.RestoreSpec {
	return sdktypes.RestoreSpec{
		Enabled:     true,
		Destination: strings.TrimSpace(restore.Spec.Destination),
		S3SecretRef: strings.TrimSpace(restore.Spec.S3SecretRef),
		Archive:     strings.TrimSpace(restore.Spec.Archive),
		Kind:        strings.TrimSpace(restore.Spec.Kind),
		IncludeWal:  restore.Spec.IncludeWal,
	}
}

func PatchBackupStatus(ctx context.Context, c client.Client, req types.NamespacedName, mutate func(*tarantoolv1alpha1.TarantoolBackupStatus)) error {
	return patchObjectStatus(ctx, c, req, func() *tarantoolv1alpha1.TarantoolBackup { return &tarantoolv1alpha1.TarantoolBackup{} }, func(cur *tarantoolv1alpha1.TarantoolBackup) {
		mutate(&cur.Status)
	})
}

func PatchRestoreStatus(ctx context.Context, c client.Client, req types.NamespacedName, mutate func(*tarantoolv1alpha1.TarantoolRestoreStatus)) error {
	return patchObjectStatus(ctx, c, req, func() *tarantoolv1alpha1.TarantoolRestore { return &tarantoolv1alpha1.TarantoolRestore{} }, func(cur *tarantoolv1alpha1.TarantoolRestore) {
		mutate(&cur.Status)
	})
}

func patchObjectStatus[T client.Object](ctx context.Context, c client.Client, req types.NamespacedName, factory func() T, mutate func(T)) error {
	return retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		cur := factory()
		if err := c.Get(ctx, req, cur); err != nil {
			return err
		}
		base, ok := cur.DeepCopyObject().(T)
		if !ok {
			return fmt.Errorf("status patch: unexpected object type %T", cur)
		}
		mutate(cur)
		return c.Status().Patch(ctx, cur, client.MergeFrom(base))
	})
}

func RequeueOnProgress(res ctrl.Result) ctrl.Result {
	if res.IsZero() {
		return ctrl.Result{RequeueAfter: RequeueAfter}
	}
	return res
}
