package multicr

import (
	"context"
	"fmt"
	"math"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	ttv2alpha1 "tarantool-operator/operators/tt/api/v2alpha1"
	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/config"
	"tarantool-operator/pkg/sdk/iproto"
	sdkmeta "tarantool-operator/pkg/sdk/meta"
	"tarantool-operator/pkg/sdk/platform"
	"tarantool-operator/pkg/sdk/tt"
	"tarantool-operator/pkg/sdk/workload/meta"
)

// ConditionDrained is set on TtReplicaset while waiting for vshard bucket drain.
const ConditionDrained = "Drained"

const bucketStatsEval = `local ok, info = pcall(function() return require('vshard').storage.info().bucket end)
if not ok or info == nil then return {active=0, pinned=0} end
return {active = info.active or 0, pinned = info.pinned or 0}`

// BucketStats holds vshard bucket counters from one storage instance.
type BucketStats struct {
	Active int
	Pinned int
}

// ProbeBucketStats queries vshard bucket counters on one running pod.
func ProbeBucketStats(ctx context.Context, h *cluster.Handle, c client.Client, pod *corev1.Pod) (BucketStats, error) {
	if h == nil || pod == nil {
		return BucketStats{}, fmt.Errorf("bucket probe: handle and pod required")
	}
	user := tt.ClientUserName(h.Plat.Credentials)
	pass, err := config.ResolveClientPassword(ctx, c, h)
	if err != nil {
		return BucketStats{}, err
	}
	tlsCfg, err := iproto.LoadTLS(ctx, c, h)
	if err != nil {
		return BucketStats{}, err
	}
	defer tlsCfg.Release()
	var tls *iproto.TLSConfig
	if tlsCfg != nil && tlsCfg.Enabled {
		tls = tlsCfg
	}
	headless := pod.Labels[meta.LabelShard]
	if headless == "" {
		headless = pod.Spec.Subdomain
	}
	addr := iproto.PodAddress(pod.Name, headless, pod.Namespace, sdkmeta.DefaultAppPort)
	cli, err := iproto.Connect(ctx, iproto.Config{Address: addr, User: user, Password: pass, TLS: tls})
	if err != nil {
		return BucketStats{}, fmt.Errorf("connect %s: %w", pod.Name, err)
	}
	defer func() { _ = cli.Close() }()
	raw, err := cli.Eval(ctx, bucketStatsEval)
	if err != nil {
		return BucketStats{}, fmt.Errorf("eval %s: %w", pod.Name, err)
	}
	return parseBucketStats(raw), nil
}

// ActiveBuckets sums active vshard buckets across running storage pods (strict: probe errors fail).
func ActiveBuckets(ctx context.Context, c client.Client, h *cluster.Handle, rs *ttv2alpha1.TtReplicaset) (BucketStats, error) {
	stats := BucketStats{}
	if rs == nil || h == nil {
		return stats, nil
	}
	var pods corev1.PodList
	if err := c.List(ctx, &pods, client.InNamespace(rs.Namespace), client.MatchingLabels{
		platform.LabelShard: rs.Name,
		meta.LabelRole:      meta.RoleStorage,
	}); err != nil {
		return stats, err
	}
	var running int
	var probed int
	for i := range pods.Items {
		p := &pods.Items[i]
		if p.Status.Phase != corev1.PodRunning {
			continue
		}
		running++
		bs, err := ProbeBucketStats(ctx, h, c, p)
		if err != nil {
			return stats, err
		}
		probed++
		stats.Active += bs.Active
		stats.Pinned += bs.Pinned
	}
	if running > 0 && probed == 0 {
		return stats, fmt.Errorf("bucket probe: %d running pods but none reachable via iproto", running)
	}
	return stats, nil
}

func parseBucketStats(raw any) BucketStats {
	out := BucketStats{}
	switch v := raw.(type) {
	case map[any]any:
		out.Active = evalInt(v["active"])
		out.Pinned = evalInt(v["pinned"])
	case map[string]any:
		out.Active = evalInt(v["active"])
		out.Pinned = evalInt(v["pinned"])
	case []any:
		if len(v) > 0 {
			return parseBucketStats(v[0])
		}
	default:
		out.Active = evalInt(raw)
	}
	return out
}

func evalInt(raw any) int {
	switch v := raw.(type) {
	case int64:
		return int(v)
	case uint64:
		if v > uint64(math.MaxInt) {
			return math.MaxInt
		}
		return int(v)
	case float64:
		return int(v)
	case int:
		return v
	case []any:
		if len(v) == 0 {
			return 0
		}
		return evalInt(v[0])
	default:
		return 0
	}
}

// ShardDrained reports whether a draining storage replicaset has no active or pinned buckets.
func ShardDrained(ctx context.Context, c client.Client, h *cluster.Handle, rs *ttv2alpha1.TtReplicaset) (bool, string, error) {
	stats, err := ActiveBuckets(ctx, c, h, rs)
	if err != nil {
		return false, "", err
	}
	if stats.Pinned > 0 {
		return false, fmt.Sprintf("waiting for pinned buckets to clear (%d pinned)", stats.Pinned), nil
	}
	if stats.Active > 0 {
		return false, fmt.Sprintf("waiting for vshard drain (%d active buckets)", stats.Active), nil
	}
	return true, "shard drained", nil
}
