package iproto

import (
	"context"
	"fmt"
	"sort"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"tarantool-operator/pkg/sdk/cluster"
	sdkmeta "tarantool-operator/pkg/sdk/meta"
	sdktypes "tarantool-operator/pkg/sdk/types"
	"tarantool-operator/pkg/sdk/workload/meta"
)

// PodAddress returns in-cluster DNS host:port for iproto dial.
func PodAddress(podName, headlessSvc, namespace string, port int32) string {
	if port == 0 {
		port = sdkmeta.DefaultAppPort
	}
	host := fmt.Sprintf("%s.%s.%s.svc.cluster.local", podName, headlessSvc, namespace)
	return fmt.Sprintf("%s:%d", host, port)
}

// ReloadAllRunning calls config:reload() on every Running app pod in the cluster.
func ReloadAllRunning(ctx context.Context, c client.Client, h *cluster.Handle, user, pass string) error {
	tlsCfg, err := LoadTLS(ctx, c, h)
	if err != nil {
		return err
	}
	defer tlsCfg.Release()
	var tls *TLSConfig
	if tlsCfg != nil && tlsCfg.Enabled {
		tls = tlsCfg
	}
	pods, err := listAppPods(ctx, c, h)
	if err != nil {
		return err
	}
	var errs []error
	for i := range pods {
		p := &pods[i]
		if p.Status.Phase != corev1.PodRunning {
			continue
		}
		headless := p.Labels[meta.LabelShard]
		if headless == "" {
			headless = p.Spec.Subdomain
		}
		addr := PodAddress(p.Name, headless, p.Namespace, sdkmeta.DefaultAppPort)
		cli, err := Connect(ctx, Config{Address: addr, User: user, Password: pass, TLS: tls})
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if err := cli.ReloadConfig(ctx); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p.Name, err))
		}
		_ = cli.Close()
	}
	if len(errs) > 0 {
		return fmt.Errorf("config reload: %v", errs)
	}
	return nil
}

// DemoteElectionPrimary calls box.ctl.demote() when replication.failover=election and pod is primary.
func DemoteElectionPrimary(ctx context.Context, h *cluster.Handle, pod *corev1.Pod, isPrimary bool, user, pass string, tls *TLSConfig) error {
	if h == nil || pod == nil || !isPrimary {
		return nil
	}
	mode := h.Config.Failover
	if mode != "" && mode != sdktypes.FailoverElection {
		return nil
	}
	headless := pod.Labels[meta.LabelShard]
	if headless == "" {
		headless = pod.Spec.Subdomain
	}
	addr := PodAddress(pod.Name, headless, pod.Namespace, sdkmeta.DefaultAppPort)
	cli, err := Connect(ctx, Config{Address: addr, User: user, Password: pass, TLS: tls})
	if err != nil {
		return fmt.Errorf("demote connect %s: %w", pod.Name, err)
	}
	defer func() { _ = cli.Close() }()
	if err := cli.Demote(ctx); err != nil {
		return fmt.Errorf("demote %s: %w", pod.Name, err)
	}
	return nil
}

// SchemaUpgradePrimary runs box.schema.upgrade() on one running storage primary.
func SchemaUpgradePrimary(ctx context.Context, h *cluster.Handle, pod *corev1.Pod, user, pass string, tls *TLSConfig) error {
	if h == nil || pod == nil {
		return nil
	}
	headless := pod.Labels[meta.LabelShard]
	if headless == "" {
		headless = pod.Spec.Subdomain
	}
	addr := PodAddress(pod.Name, headless, pod.Namespace, sdkmeta.DefaultAppPort)
	cli, err := Connect(ctx, Config{Address: addr, User: user, Password: pass, TLS: tls})
	if err != nil {
		return fmt.Errorf("schema upgrade connect %s: %w", pod.Name, err)
	}
	defer func() { _ = cli.Close() }()
	if err := cli.SchemaUpgrade(ctx); err != nil {
		return fmt.Errorf("schema upgrade %s: %w", pod.Name, err)
	}
	return nil
}

func listAppPods(ctx context.Context, c client.Client, h *cluster.Handle) ([]corev1.Pod, error) {
	match := map[string]string{}
	if h.Labels.InstanceKey != "" {
		match[h.Labels.InstanceKey] = h.Instance()
	}
	var list corev1.PodList
	if err := c.List(ctx, &list, client.InNamespace(h.Namespace()), client.MatchingLabels(match)); err != nil {
		return nil, err
	}
	out := make([]corev1.Pod, 0, len(list.Items))
	for i := range list.Items {
		p := list.Items[i]
		role := p.Labels[meta.LabelRole]
		if role != meta.RoleStorage && role != meta.RoleRouter {
			continue
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
