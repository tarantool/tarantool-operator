package backup

import (
	"context"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"tarantool-operator/pkg/sdk/cluster"
)

// RestoreScaffoldReady reports whether stop+restore may start (portal model).
//
// Create-from-restore first brings up an empty cluster (storage PVCs + pods).
// Once the scaffold exists — or restore already started (member Jobs / drained) —
// the controller may delete storage pods and attach PVCs to restore Jobs.
//
// Once all storage data PVCs are Bound, scaffold is considered ready even if some
// pods are still Terminating. Waiting for a fully empty pod set would unblock
// workloads mid-drain and recreate pods in a loop.
func RestoreScaffoldReady(ctx context.Context, c client.Client, h *cluster.Handle) (bool, string, error) {
	members, err := restoreMembersFromHandle(h, "")
	if err != nil {
		return false, "", err
	}
	ns := h.Namespace()

	if started, err := restoreMemberJobsExist(ctx, c, ns, members); err != nil {
		return false, "", err
	} else if started {
		return true, "", nil
	}

	allPVCs, allBound, allPods, err := restoreStorageScaffoldState(ctx, c, h, ns, members)
	if err != nil {
		return false, "", err
	}
	return restoreScaffoldDecision(allPVCs, allBound, allPods)
}

func restoreMemberJobsExist(ctx context.Context, c client.Client, ns string, members []restoreMember) (bool, error) {
	for _, mem := range members {
		job := &batchv1.Job{}
		err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: mem.name}, job)
		if err == nil {
			return true, nil
		}
		if !apierrors.IsNotFound(err) {
			return false, err
		}
	}
	return false, nil
}

func restoreStorageScaffoldState(
	ctx context.Context,
	c client.Client,
	h *cluster.Handle,
	ns string,
	members []restoreMember,
) (bool, bool, bool, error) {
	allPVCs := true
	allBound := true
	allPods := true
	for _, mem := range members {
		pvcOK, boundOK, err := restoreDataPVCReady(ctx, c, ns, "data-"+mem.podName)
		if err != nil {
			return false, false, false, err
		}
		if !pvcOK {
			allPVCs = false
			allBound = false
		} else if !boundOK {
			allBound = false
		}
		if h.Plat.Persistence.WALEnabled {
			walOK, walBound, err := restoreDataPVCReady(ctx, c, ns, "wal-"+mem.podName)
			if err != nil {
				return false, false, false, err
			}
			if !walOK {
				allPVCs = false
				allBound = false
			} else if !walBound {
				allBound = false
			}
		}
		pod := &corev1.Pod{}
		err = c.Get(ctx, types.NamespacedName{Namespace: ns, Name: mem.podName}, pod)
		switch {
		case apierrors.IsNotFound(err):
			allPods = false
		case err != nil:
			return false, false, false, err
		}
	}
	return allPVCs, allBound, allPods, nil
}

func restoreDataPVCReady(ctx context.Context, c client.Client, ns, name string) (bool, bool, error) {
	pvc := &corev1.PersistentVolumeClaim{}
	err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: name}, pvc)
	switch {
	case apierrors.IsNotFound(err):
		return false, false, nil
	case err != nil:
		return false, false, err
	default:
		return true, pvc.Status.Phase == corev1.ClaimBound, nil
	}
}

func restoreScaffoldDecision(allPVCs, allBound, allPods bool) (bool, string, error) {
	switch {
	case allPVCs && allPods:
		return true, "", nil
	case allBound:
		return true, "", nil
	case !allPVCs:
		return false, "waiting for empty cluster storage PVCs before restore", nil
	default:
		return false, "waiting for empty cluster storage pods before restore", nil
	}
}
