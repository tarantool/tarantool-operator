package config

import (
	"context"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"

	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
	"tarantool-operator/pkg/sdk/objectutil"
	"tarantool-operator/pkg/sdk/topology"
)

// TopologyCountsFromNative parses spec.config and returns storage/router shard×RF counts.
func TopologyCountsFromNative(cfg *commonv1.NativeConfig) (GroupTopology, GroupTopology, bool, bool, error) {
	var zero GroupTopology
	if cfg == nil {
		return zero, zero, false, false, nil
	}
	hier, err := ParseNativeConfigHierarchy(NativeConfigRaw(cfg))
	if err != nil {
		return zero, zero, false, false, fmt.Errorf("parse product config: %w", err)
	}
	st, rt, stOK, rtOK := TopologyFromHierarchy(hier)
	return st, rt, stOK, rtOK, nil
}

// NativeConfigRaw returns the embedded RawExtension for a NativeConfig pointer.
func NativeConfigRaw(cfg *commonv1.NativeConfig) *runtime.RawExtension {
	if cfg == nil {
		return nil
	}
	return &cfg.RawExtension
}

// PatchObjectOnConflict loads obj at key, applies mutate, patches if changed.
func PatchObjectOnConflict(ctx context.Context, c client.Client, key types.NamespacedName, obj client.Object, mutate func() bool) error {
	return retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		if err := c.Get(ctx, key, obj); err != nil {
			if apierrors.IsNotFound(err) {
				return nil
			}
			return err
		}
		if !mutate() {
			return nil
		}
		base, err := objectutil.DeepCopy(obj)
		if err != nil {
			return err
		}
		return c.Patch(ctx, obj, client.MergeFrom(base))
	})
}

// SyncProductGroupsFromConfig patches storage/router group CR counts from spec.config.groups.
func SyncProductGroupsFromConfig(
	cfg *commonv1.NativeConfig,
	patchStorage func(replicasets, replicas int32) error,
	patchRouters func(replicas int32) error,
) error {
	if cfg == nil {
		return nil
	}
	st, rt, stOK, rtOK, err := TopologyCountsFromNative(cfg)
	if err != nil {
		return err
	}
	if stOK && patchStorage != nil {
		if err := patchStorage(topology.Int32Count(st.ReplicasetCount), topology.Int32Count(st.ReplicaCount)); err != nil {
			return err
		}
	}
	if rtOK && patchRouters != nil {
		if err := patchRouters(topology.Int32Count(rt.ReplicasetCount)); err != nil {
			return err
		}
	}
	return nil
}

// PatchStorageGroupTopology updates replicasets×replicas on a named storage group CR.
func PatchStorageGroupTopology[T any, PT interface {
	client.Object
	*T
}](
	ctx context.Context,
	c client.Client,
	key types.NamespacedName,
	clusterName string,
	replicasets, replicas int32,
	prototype PT,
	spec func(PT) (cluster string, curRS, curR int32, set func(int32, int32)),
) error {
	if replicasets <= 0 || replicas <= 0 {
		return nil
	}
	obj := prototype
	return PatchObjectOnConflict(ctx, c, key, obj, func() bool {
		cn, curRS, curR, apply := spec(obj)
		if cn != clusterName {
			return false
		}
		if curRS == replicasets && curR == replicas {
			return false
		}
		apply(replicasets, replicas)
		return true
	})
}

// PatchRouterGroupTopology updates router replica count on a named router group CR.
func PatchRouterGroupTopology[T any, PT interface {
	client.Object
	*T
}](
	ctx context.Context,
	c client.Client,
	key types.NamespacedName,
	clusterName string,
	replicas int32,
	prototype PT,
	spec func(PT) (cluster string, cur int32, set func(int32)),
) error {
	if replicas <= 0 {
		return nil
	}
	obj := prototype
	return PatchObjectOnConflict(ctx, c, key, obj, func() bool {
		cn, cur, apply := spec(obj)
		if cn != clusterName || cur == replicas {
			return false
		}
		apply(replicas)
		return true
	})
}
