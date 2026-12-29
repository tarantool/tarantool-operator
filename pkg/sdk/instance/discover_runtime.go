package instance

import (
	"context"
	"fmt"
	"sort"
	"strings"

	corev1 "k8s.io/api/core/v1"

	"tarantool-operator/pkg/sdk/cluster"
	sdkconfig "tarantool-operator/pkg/sdk/config"
	"tarantool-operator/pkg/sdk/iproto"
	sdkmeta "tarantool-operator/pkg/sdk/meta"
	"tarantool-operator/pkg/sdk/runtime/observe"
	"tarantool-operator/pkg/sdk/tt"
)

// reconcileRuntimeDiscover probes box.info.ro via iproto and patches vshard-role labels.
func (m *DiscoverManager) reconcileRuntimeDiscover(ctx context.Context, h *cluster.Handle, ready bool) (DiscoverResult, error) {
	gen, res, done := discoverPreamble(h, ready)
	if done {
		return res, nil
	}

	snap, err := Discover(ctx, m.Client, h)
	if err != nil {
		return res, err
	}
	var storage []corev1.Pod
	for _, mem := range snap.ByName {
		if mem.Role == RoleStorage {
			storage = append(storage, mem.Pod)
		}
	}
	sort.Slice(storage, func(i, j int) bool { return storage[i].Name < storage[j].Name })
	if len(storage) == 0 {
		res.Message = msgNoStoragePodsToDiscover
		return res, nil
	}

	tlsCfg, err := iproto.LoadTLS(ctx, m.Client, h)
	if err != nil {
		return res, fmt.Errorf("discover tls: %w", err)
	}
	defer tlsCfg.Release()

	user := tt.ClientUserName(h.Plat.Credentials)
	pass, err := sdkconfig.ResolveClientPassword(ctx, m.Client, h)
	if err != nil {
		return res, err
	}

	var patched int
	for i := range storage {
		p := &storage[i]
		role, err := probeVShardRole(ctx, p, user, pass, tlsCfg)
		if err != nil {
			if isDiscoverRetryable(err) {
				res.InProgress = true
				res.Message = fmt.Sprintf("discover runtime: waiting for %s", p.Name)
				return res, nil
			}
			return res, fmt.Errorf("probe %s: %w", p.Name, err)
		}
		if err := observe.PatchVShardRoleLabel(ctx, m.Client, p, role); err != nil {
			return res, err
		}
		patched++
	}
	if patched == 0 {
		res.Message = "no storage pods probed"
		return res, nil
	}
	if err := patchAnnotation(ctx, m.Client, h.Object, AnnotationDiscoverGen, gen); err != nil {
		return res, err
	}
	res.Message = fmt.Sprintf("discover runtime: patched %d storage pods", patched)
	return res, nil
}

func isDiscoverRetryable(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, sub := range []string{"connect", "connection refused", "no such host", "i/o timeout", "not connected"} {
		if strings.Contains(msg, sub) {
			return true
		}
	}
	return false
}

func probeVShardRole(
	ctx context.Context,
	pod *corev1.Pod,
	user, pass string,
	tlsCfg *iproto.TLSConfig,
) (string, error) {
	headless := pod.Labels[LabelShard]
	if headless == "" {
		headless = pod.Spec.Subdomain
	}
	addr := iproto.PodAddress(pod.Name, headless, pod.Namespace, sdkmeta.DefaultAppPort)
	var tls *iproto.TLSConfig
	if tlsCfg != nil && tlsCfg.Enabled {
		tls = tlsCfg
	}
	cli, err := iproto.Connect(ctx, iproto.Config{Address: addr, User: user, Password: pass, TLS: tls})
	if err != nil {
		return "", err
	}
	defer func() { _ = cli.Close() }()
	ro, err := cli.BoxReadOnly(ctx)
	if err != nil {
		return "", err
	}
	if ro {
		return VShardRoleReplica, nil
	}
	return VShardRolePrimary, nil
}
