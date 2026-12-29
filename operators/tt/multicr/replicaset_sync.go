package multicr

import (
	"context"
	"fmt"
	"sort"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	commonv1 "tarantool-operator/pkg/sdk/api/common/v1alpha1"
	"tarantool-operator/pkg/sdk/platform"
)

const AnnotationDraining = platform.AnnDraining

// Labels are platform label keys used to correlate TtReplicaset with product group CRs.
type Labels struct {
	ClusterName string
	GroupName   string
}

// PlatformLabels returns the shared platform label keys (tarantool.example.org).
func PlatformLabels() Labels {
	return Labels{
		ClusterName: platform.LabelClusterName,
		GroupName:   platform.LabelGroup,
	}
}

func ClusterLabelMap(labels Labels, clusterName, group string) map[string]string {
	return map[string]string{
		labels.ClusterName: clusterName,
		labels.GroupName:   group,
	}
}

// PruneReplicasets applies scale-down policy for surplus replicasets in a group.
func PruneReplicasets(
	ctx context.Context,
	c client.Client,
	namespace, clusterName, group string,
	wantNames map[string]struct{},
	policy commonv1.ScaleDownPolicy,
	labels Labels,
) error {
	var list ttv2alpha1.TtReplicasetList
	if err := c.List(ctx, &list, client.InNamespace(namespace), client.MatchingLabels{
		labels.ClusterName: clusterName,
		labels.GroupName:   group,
	}); err != nil {
		return err
	}
	if policy == "" {
		policy = commonv1.ScaleDownPolicyDrain
	}
	surplus := surplusReplicasets(list.Items, wantNames)
	switch policy {
	case commonv1.ScaleDownPolicyForbid:
		return nil
	case commonv1.ScaleDownPolicyDrain:
		for i := range surplus {
			if err := DrainReplicaset(ctx, c, &surplus[i]); err != nil {
				return err
			}
		}
		return nil
	default:
		for i := range list.Items {
			rs := &list.Items[i]
			if _, ok := wantNames[rs.Name]; ok {
				continue
			}
			if err := c.Delete(ctx, rs); err != nil && !apierrors.IsNotFound(err) {
				return err
			}
		}
		return nil
	}
}

func surplusReplicasets(items []ttv2alpha1.TtReplicaset, want map[string]struct{}) []ttv2alpha1.TtReplicaset {
	out := make([]ttv2alpha1.TtReplicaset, 0)
	for i := range items {
		rs := items[i]
		if _, ok := want[rs.Name]; !ok {
			out = append(out, rs)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out
}

// DrainReplicaset marks a replicaset for graceful shard drain (sharding.weight: 0).
func DrainReplicaset(ctx context.Context, c client.Client, rs *ttv2alpha1.TtReplicaset) error {
	if rs.Annotations != nil && rs.Annotations[AnnotationDraining] == "true" {
		return nil
	}
	key := types.NamespacedName{Namespace: rs.Namespace, Name: rs.Name}
	return retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		var cur ttv2alpha1.TtReplicaset
		if err := c.Get(ctx, key, &cur); err != nil {
			return err
		}
		base := cur.DeepCopy()
		if cur.Annotations == nil {
			cur.Annotations = map[string]string{}
		}
		cur.Annotations[AnnotationDraining] = "true"
		cur.Spec.Config = drainWeightConfig(cur.Spec.Config)
		return c.Patch(ctx, &cur, client.MergeFrom(base))
	})
}

func drainWeightConfig(cfg *commonv1.NativeConfig) *commonv1.NativeConfig {
	const drainYAML = "sharding:\n  weight: 0\n"
	if cfg == nil || len(cfg.Raw) == 0 {
		return &commonv1.NativeConfig{RawExtension: runtime.RawExtension{Raw: []byte(drainYAML)}}
	}
	merged := append(append([]byte(nil), cfg.Raw...), '\n')
	merged = append(merged, []byte(drainYAML)...)
	return &commonv1.NativeConfig{RawExtension: runtime.RawExtension{Raw: merged}}
}

// EffectiveReplicasetCount caps scale-down when policy is Forbid.
func EffectiveReplicasetCount(specCount int32, existing int, policy commonv1.ScaleDownPolicy) int {
	want := int(specCount)
	if want < 0 {
		want = 0
	}
	if policy == commonv1.ScaleDownPolicyForbid && want < existing {
		return existing
	}
	return want
}

// ReplicasetListCount returns replicasets in one product group.
func ReplicasetListCount(ctx context.Context, c client.Client, ns, cluster, group string, labels Labels) (int, error) {
	var list ttv2alpha1.TtReplicasetList
	if err := c.List(ctx, &list, client.InNamespace(ns), client.MatchingLabels{
		labels.ClusterName: cluster,
		labels.GroupName:   group,
	}); err != nil {
		return 0, err
	}
	return len(list.Items), nil
}

// ForbidScaleDownMessage explains blocked scale-down.
func ForbidScaleDownMessage(want, existing int) string {
	return fmt.Sprintf("scale down forbidden: spec.replicasets=%d but %d replicasets exist", want, existing)
}

// MapReplicasetToProductGroup enqueues the product group CR when a TtReplicaset changes.
func MapReplicasetToProductGroup(labels Labels) func(context.Context, client.Object) []reconcile.Request {
	return func(_ context.Context, obj client.Object) []reconcile.Request {
		rs, ok := obj.(*ttv2alpha1.TtReplicaset)
		if !ok {
			return nil
		}
		group := rs.Labels[labels.GroupName]
		if group == "" {
			group = rs.Spec.Group
		}
		if group == "" {
			return nil
		}
		return []reconcile.Request{{NamespacedName: types.NamespacedName{
			Namespace: rs.Namespace,
			Name:      group,
		}}}
	}
}

// SumReadyReplicas totals ready replicas in a group.
func SumReadyReplicas(ctx context.Context, c client.Client, ns, cluster, group string, labels Labels) (int32, error) {
	var list ttv2alpha1.TtReplicasetList
	if err := c.List(ctx, &list, client.InNamespace(ns), client.MatchingLabels{
		labels.ClusterName: cluster,
		labels.GroupName:   group,
	}); err != nil {
		return 0, err
	}
	var ready int32
	for i := range list.Items {
		ready += list.Items[i].Status.ReadyReplicas
	}
	return ready, nil
}
