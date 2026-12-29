package lifecycle

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/config"
	"tarantool-operator/pkg/sdk/instance"
	"tarantool-operator/pkg/sdk/iproto"
	sdkmeta "tarantool-operator/pkg/sdk/meta"
	"tarantool-operator/pkg/sdk/tt"
	"tarantool-operator/pkg/sdk/workload/meta"
)

const replicationUpstreamEval = `local me = box.info.replication[box.info.id]
if me == nil or me.upstream == nil then return false end
return me.upstream.status == 'follow'`

// HasWritablePeerInShard reports another ready storage peer in the shard with upstream.status == follow.
func HasWritablePeerInShard(
	ctx context.Context,
	c client.Client,
	h *cluster.Handle,
	snap instance.Snapshot,
	primary corev1.Pod,
	shardKey string,
) (bool, error) {
	pShard := primary.Labels[shardKey]
	user := tt.ClientUserName(h.Plat.Credentials)
	pass, err := config.ResolveClientPassword(ctx, c, h)
	if err != nil {
		return false, err
	}
	tlsCfg, err := iproto.LoadTLS(ctx, c, h)
	if err != nil {
		return false, err
	}
	defer tlsCfg.Release()
	var tls *iproto.TLSConfig
	if tlsCfg != nil && tlsCfg.Enabled {
		tls = tlsCfg
	}
	for name, mem := range snap.ByName {
		if name == primary.Name || mem.Role != meta.RoleStorage {
			continue
		}
		if pShard != "" && mem.Pod.Labels[shardKey] != pShard {
			continue
		}
		if !instance.PodReady(mem.Pod) {
			continue
		}
		up, err := replicationUpstreamOnPod(ctx, &mem.Pod, user, pass, tls)
		if err != nil {
			return false, err
		}
		if up {
			return true, nil
		}
	}
	return false, nil
}

func replicationUpstreamOnPod(ctx context.Context, pod *corev1.Pod, user, pass string, tls *iproto.TLSConfig) (bool, error) {
	headless := pod.Labels[meta.LabelShard]
	if headless == "" {
		headless = pod.Spec.Subdomain
	}
	addr := iproto.PodAddress(pod.Name, headless, pod.Namespace, sdkmeta.DefaultAppPort)
	cli, err := iproto.Connect(ctx, iproto.Config{Address: addr, User: user, Password: pass, TLS: tls})
	if err != nil {
		return false, fmt.Errorf("connect %s: %w", pod.Name, err)
	}
	defer func() { _ = cli.Close() }()
	raw, err := cli.Eval(ctx, replicationUpstreamEval)
	if err != nil {
		return false, err
	}
	return evalBool(raw)
}

func evalBool(raw any) (bool, error) {
	switch v := raw.(type) {
	case bool:
		return v, nil
	case int64:
		return v != 0, nil
	case uint64:
		return v != 0, nil
	case float64:
		return v != 0, nil
	case []any:
		if len(v) == 0 {
			return false, fmt.Errorf("empty eval response")
		}
		return evalBool(v[0])
	default:
		return false, fmt.Errorf("unexpected eval type %T", raw)
	}
}
