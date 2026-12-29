package config

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/iproto"
	sdknaming "tarantool-operator/pkg/sdk/naming"
	"tarantool-operator/pkg/sdk/platform"
	"tarantool-operator/pkg/sdk/tt"
	"tarantool-operator/pkg/sdk/workload/meta"
)

const (
	AnnotationConfigRestart = platform.AnnConfigRestart

	primaryUpdateRestart    = "restart"
	primaryUpdateSwitchover = "switchover"

	configRestartRoleReplica = "replica"
	configRestartRolePrimary = "primary"
)

// ConfigRestartResult is the outcome of one ReconcileConfigRestart pass.
type ConfigRestartResult struct {
	Done       bool
	InProgress bool
	Pending    int
	Deleted    string
	Patched    int
	Message    string
}

type configRestartWant struct {
	Memtx int64
	Wal   string
}

func desiredConfigRestart(h *cluster.Handle) configRestartWant {
	a := globalRestartKnobsFromConfig(h)
	return configRestartWant{Memtx: a.MemtxMemoryBytes, Wal: a.WalMode}
}

func formatConfigRestart(w configRestartWant) string {
	return fmt.Sprintf("memtx=%d;wal=%s", w.Memtx, w.Wal)
}

func parseConfigRestart(s string) (configRestartWant, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return configRestartWant{}, fmt.Errorf("empty config-restart annotation")
	}
	var out configRestartWant
	okMemtx, okWal := false, false
	for _, part := range strings.Split(s, ";") {
		k, v, found := strings.Cut(part, "=")
		if !found {
			continue
		}
		switch k {
		case yamlKeyMemtx:
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil {
				return configRestartWant{}, fmt.Errorf("memtx: %w", err)
			}
			if n <= 0 {
				return configRestartWant{}, fmt.Errorf("memtx must be > 0")
			}
			out.Memtx = n
			okMemtx = true
		case "wal":
			v = strings.TrimSpace(v)
			if v == "" {
				return configRestartWant{}, fmt.Errorf("empty wal")
			}
			out.Wal = v
			okWal = true
		}
	}
	if !okMemtx || !okWal {
		return configRestartWant{}, fmt.Errorf("incomplete config-restart annotation")
	}
	return out, nil
}

func ApplyConfigRestartAnnotation(pod *corev1.Pod, h *cluster.Handle) {
	if pod == nil {
		return
	}
	if pod.Annotations == nil {
		pod.Annotations = map[string]string{}
	}
	pod.Annotations[AnnotationConfigRestart] = formatConfigRestart(desiredConfigRestart(h))
}

func configRestartNeedsRestart(got configRestartWant, ok bool, want configRestartWant) bool {
	if !ok {
		return true
	}
	if want.Memtx < got.Memtx {
		return true
	}
	if want.Wal != got.Wal {
		return true
	}
	return false
}

func configRestartNeedsPatch(got configRestartWant, ok bool, want configRestartWant) bool {
	if !ok {
		return false
	}
	if want.Wal != got.Wal {
		return false
	}
	return want.Memtx > got.Memtx
}

type configRestartMember struct {
	Pod     corev1.Pod
	Primary bool
}

// ReconcileConfigRestart applies restart-required app knobs after config publish.
func (r *Reconciler) ReconcileConfigRestart(ctx context.Context, h *cluster.Handle) (ConfigRestartResult, error) {
	res := ConfigRestartResult{}
	want := desiredConfigRestart(h)
	wantAnn := formatConfigRestart(want)

	members, err := listConfigRestartMembers(ctx, r.Client, h)
	if err != nil {
		return res, err
	}

	stale, err := r.scanConfigRestartMembers(ctx, members, want, wantAnn, &res)
	if err != nil {
		return res, err
	}

	res.Pending = len(stale)
	if len(stale) == 0 {
		res.Done = true
		if res.Patched > 0 {
			res.Message = fmt.Sprintf("config restart annotations updated (%d pods)", res.Patched)
		} else {
			res.Message = "router/storage pods match restart-required config"
		}
		return res, nil
	}
	return r.deleteConfigRestartVictim(ctx, h, members, stale, &res)
}

func (r *Reconciler) scanConfigRestartMembers(
	ctx context.Context,
	members []configRestartMember,
	want configRestartWant,
	wantAnn string,
	res *ConfigRestartResult,
) ([]configRestartMember, error) {
	var stale []configRestartMember
	for i := range members {
		m := members[i]
		p := m.Pod
		ann := ""
		if p.Annotations != nil {
			ann = p.Annotations[AnnotationConfigRestart]
		}
		got, err := parseConfigRestart(ann)
		ok := err == nil
		if configRestartNeedsRestart(got, ok, want) {
			stale = append(stale, m)
			continue
		}
		if configRestartNeedsPatch(got, ok, want) {
			base := p.DeepCopy()
			if p.Annotations == nil {
				p.Annotations = map[string]string{}
			}
			p.Annotations[AnnotationConfigRestart] = wantAnn
			if err := r.Client.Patch(ctx, &p, client.MergeFrom(base)); err != nil {
				return nil, fmt.Errorf("patch config-restart on %s: %w", p.Name, err)
			}
			res.Patched++
		}
	}
	return stale, nil
}

func (r *Reconciler) deleteConfigRestartVictim(
	ctx context.Context,
	h *cluster.Handle,
	members []configRestartMember,
	stale []configRestartMember,
	res *ConfigRestartResult,
) (ConfigRestartResult, error) {
	sort.SliceStable(stale, func(i, j int) bool {
		if stale[i].Primary != stale[j].Primary {
			return !stale[i].Primary && stale[j].Primary
		}
		ri := sdknaming.AtoiLabel(stale[i].Pod.Labels[meta.LabelReplica])
		rj := sdknaming.AtoiLabel(stale[j].Pod.Labels[meta.LabelReplica])
		if ri != rj {
			return ri > rj
		}
		return stale[i].Pod.Name < stale[j].Pod.Name
	})
	victim := stale[0]
	method := h.Plat.PrimaryUpdateMethod
	if method == "" {
		method = primaryUpdateRestart
	}
	if victim.Primary && method == primaryUpdateSwitchover {
		if !configRestartHasReadyPeer(members, victim.Pod) {
			res.InProgress = true
			res.Message = fmt.Sprintf("config restart: waiting for ready peer in shard before deleting primary %s", victim.Pod.Name)
			return *res, nil
		}
	}
	if err := demoteBeforeConfigRestart(ctx, r.Client, h, victim); err != nil {
		return *res, err
	}

	if err := r.Client.Delete(ctx, &victim.Pod); err != nil {
		return *res, fmt.Errorf("delete pod %s for config restart: %w", victim.Pod.Name, err)
	}
	res.Deleted = victim.Pod.Name
	res.InProgress = true
	role := configRestartRoleReplica
	if victim.Primary {
		role = configRestartRolePrimary
	}
	res.Message = fmt.Sprintf("deleted %s pod %s for config restart (%d remaining)", role, victim.Pod.Name, len(stale)-1)
	return *res, nil
}

func listConfigRestartMembers(ctx context.Context, c client.Client, h *cluster.Handle) ([]configRestartMember, error) {
	ls := h.Labels
	if ls.AppNameKey == "" {
		ls = meta.DefaultLabelScheme()
	}
	instance := h.Instance()
	var pods corev1.PodList
	if err := c.List(ctx, &pods, client.InNamespace(h.Namespace()), client.MatchingLabels{
		ls.AppNameKey:  ls.AppNameVal,
		ls.InstanceKey: instance,
	}); err != nil {
		return nil, err
	}
	out := make([]configRestartMember, 0, len(pods.Items))
	for i := range pods.Items {
		p := pods.Items[i]
		if h.Object.GetUID() != "" && !metav1.IsControlledBy(&p, h.Object) {
			continue
		}
		role := p.Labels[meta.LabelRole]
		if role != meta.RoleStorage && role != meta.RoleRouter {
			continue
		}
		rep := sdknaming.AtoiLabel(p.Labels[meta.LabelReplica])
		primary := role == meta.RoleStorage && isConfigRestartPrimary(&p, rep)
		out = append(out, configRestartMember{Pod: p, Primary: primary})
	}
	return out, nil
}

func isConfigRestartPrimary(p *corev1.Pod, replicaIdx int) bool {
	switch p.Labels[meta.LabelVShardRole] {
	case "master", "primary":
		return true
	case "replica":
		return false
	}
	return replicaIdx == 0
}

func configRestartHasReadyPeer(members []configRestartMember, primary corev1.Pod) bool {
	pShard := primary.Labels[meta.LabelShard]
	for _, m := range members {
		if m.Pod.Name == primary.Name || m.Pod.Labels[meta.LabelRole] != meta.RoleStorage {
			continue
		}
		if pShard != "" && m.Pod.Labels[meta.LabelShard] != pShard {
			continue
		}
		for _, c := range m.Pod.Status.Conditions {
			if c.Type == corev1.PodReady && c.Status == corev1.ConditionTrue {
				return true
			}
		}
	}
	return false
}

func demoteBeforeConfigRestart(ctx context.Context, c client.Client, h *cluster.Handle, victim configRestartMember) error {
	if !victim.Primary {
		return nil
	}
	user := tt.ClientUserName(h.Plat.Credentials)
	pass, err := ResolveClientPassword(ctx, c, h)
	if err != nil {
		return nil
	}
	tlsCfg, err := iproto.LoadTLS(ctx, c, h)
	if err != nil {
		return err
	}
	defer tlsCfg.Release()
	var tls *iproto.TLSConfig
	if tlsCfg != nil && tlsCfg.Enabled {
		tls = tlsCfg
	}
	return iproto.DemoteElectionPrimary(ctx, h, &victim.Pod, true, user, pass, tls)
}
