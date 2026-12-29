package lifecycle

import (
	"context"
	"fmt"
	"sort"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/config"
	"tarantool-operator/pkg/sdk/instance"
	"tarantool-operator/pkg/sdk/iproto"
	sdknaming "tarantool-operator/pkg/sdk/naming"
	"tarantool-operator/pkg/sdk/tt"
	sdktypes "tarantool-operator/pkg/sdk/types"
)

const (
	PrimaryUpdateMethodRestart    = "restart"
	PrimaryUpdateMethodSwitchover = "switchover"
)

// UpgradeResult describes rolling image replacement progress.
type UpgradeResult struct {
	DesiredImage string
	Pending      int
	Deleted      string
	Done         bool
	InProgress   bool
	Message      string
}

// UpgradeManager deletes at most one stale-image pod per reconcile (replicas before primaries).
type UpgradeManager struct {
	Client client.Client
}

// Reconcile rolls app and router pods toward Plat.Images.App.
func (m *UpgradeManager) Reconcile(ctx context.Context, h *cluster.Handle) (UpgradeResult, error) {
	res := UpgradeResult{}
	if m == nil || m.Client == nil || h == nil {
		return res, fmt.Errorf("upgrade: manager and handle required")
	}
	desiredApp := h.Plat.Images.App
	if desiredApp == "" {
		res.Done = true
		res.Message = "no desired image"
		return res, nil
	}
	res.DesiredImage = desiredApp

	snap, err := instance.Discover(ctx, m.Client, h)
	if err != nil {
		return res, err
	}

	_, replicaKey := upgradeLabelKeys(h)
	stale := collectStaleImagePods(snap, desiredApp)
	res.Pending = len(stale)
	if len(stale) == 0 {
		res.Done = true
		res.Message = "all owned pods on desired image"
		return res, nil
	}

	sortStaleForUpgrade(stale, snap, replicaKey)
	victim := stale[0]
	shardKey, _ := upgradeLabelKeys(h)
	if wait := upgradeQuorumGate(snap, victim, h, shardKey); wait != nil {
		res.Message = wait.Message
		res.InProgress = true
		return res, nil
	}
	method := h.Plat.PrimaryUpdateMethod
	if method == "" {
		method = PrimaryUpdateMethodRestart
	}
	isPrimary := snap.IsPrimary(victim.Name)
	if wait, err := upgradePrimaryDeleteGate(ctx, m.Client, h, snap, victim); err != nil {
		return res, err
	} else if wait != nil {
		res.Message = wait.Message
		res.InProgress = true
		return res, nil
	}
	if isPrimary {
		if err := demoteBeforeUpgrade(ctx, m.Client, h, &victim, method); err != nil {
			return res, err
		}
	}

	if err := m.Client.Delete(ctx, &victim); err != nil {
		return res, fmt.Errorf("delete pod %s for upgrade: %w", victim.Name, err)
	}
	res.Deleted = victim.Name
	role := "replica"
	if isPrimary {
		role = "primary"
	}
	res.Message = fmt.Sprintf("deleted stale %s pod %s (%d remaining)", role, victim.Name, len(stale)-1)
	return res, nil
}

type upgradeSwitchoverWait struct {
	Message string
}

func upgradePrimaryDeleteGate(ctx context.Context, c client.Client, h *cluster.Handle, snap instance.Snapshot, victim corev1.Pod) (*upgradeSwitchoverWait, error) {
	if !snap.IsPrimary(victim.Name) {
		return nil, nil
	}
	if h.Plat.Topology.StorageReplicas <= 1 {
		return nil, nil
	}
	shardKey, _ := upgradeLabelKeys(h)
	if !hasReadyPeerInShard(snap, victim, shardKey) {
		return &upgradeSwitchoverWait{
			Message: fmt.Sprintf("rolling: waiting for ready peer in shard before deleting primary %s", victim.Name),
		}, nil
	}
	if _, err := config.ResolveClientPassword(ctx, c, h); err != nil {
		return nil, nil //nolint:nilerr // replication follow probe is optional when creds are unavailable
	}
	following, ferr := HasWritablePeerInShard(ctx, c, h, snap, victim, shardKey)
	if ferr != nil {
		return nil, fmt.Errorf("primary delete upstream check: %w", ferr)
	}
	if !following {
		return &upgradeSwitchoverWait{
			Message: fmt.Sprintf("rolling: waiting for peer with upstream.status=follow in shard (primary %s)", victim.Name),
		}, nil
	}
	return nil, nil
}

func upgradeQuorumGate(snap instance.Snapshot, victim corev1.Pod, h *cluster.Handle, shardKey string) *upgradeSwitchoverWait {
	mem, ok := snap.ByName[victim.Name]
	if !ok || mem.Role != sdktypes.RoleStorage {
		return nil
	}
	rf := h.Plat.Topology.StorageReplicas
	if rf <= 1 || instance.QuorumPreservedAfterDelete(snap, victim, shardKey, rf) {
		return nil
	}
	return &upgradeSwitchoverWait{
		Message: fmt.Sprintf("quorum: waiting for enough ready peers in shard before deleting %s", victim.Name),
	}
}

func demoteBeforeUpgrade(ctx context.Context, c client.Client, h *cluster.Handle, pod *corev1.Pod, method string) error {
	user := tt.ClientUserName(h.Plat.Credentials)
	pass, err := config.ResolveClientPassword(ctx, c, h)
	if err != nil {
		return nil
	}
	tlsCfg, err := iproto.LoadTLS(ctx, c, h)
	if err != nil {
		if method == PrimaryUpdateMethodSwitchover {
			return fmt.Errorf("demote tls: %w", err)
		}
		return nil
	}
	defer tlsCfg.Release()
	var tls *iproto.TLSConfig
	if tlsCfg != nil && tlsCfg.Enabled {
		tls = tlsCfg
	}
	if err := iproto.DemoteElectionPrimary(ctx, h, pod, true, user, pass, tls); err != nil {
		if method == PrimaryUpdateMethodSwitchover {
			return fmt.Errorf("demote primary %s: %w", pod.Name, err)
		}
	}
	return nil
}

func upgradeLabelKeys(h *cluster.Handle) (string, string) {
	return h.Labels.ShardKey(), h.Labels.ReplicaKey()
}

func collectStaleImagePods(snap instance.Snapshot, desiredApp string) []corev1.Pod {
	stale := make([]corev1.Pod, 0, len(snap.ByName))
	for _, mem := range snap.ByName {
		p := mem.Pod
		if len(p.Spec.Containers) == 0 {
			continue
		}
		if desiredApp == "" || p.Spec.Containers[0].Image == desiredApp {
			continue
		}
		stale = append(stale, p)
	}
	return stale
}

func hasReadyPeerInShard(snap instance.Snapshot, primary corev1.Pod, shardKey string) bool {
	pShard := primary.Labels[shardKey]
	for name, mem := range snap.ByName {
		if name == primary.Name || mem.Role != sdktypes.RoleStorage {
			continue
		}
		if pShard != "" && mem.Pod.Labels[shardKey] != pShard {
			continue
		}
		for _, c := range mem.Pod.Status.Conditions {
			if c.Type == corev1.PodReady && c.Status == corev1.ConditionTrue {
				return true
			}
		}
	}
	return false
}

func sortStaleForUpgrade(pods []corev1.Pod, snap instance.Snapshot, replicaKey string) {
	sort.SliceStable(pods, func(i, j int) bool {
		pi, pj := snap.IsPrimary(pods[i].Name), snap.IsPrimary(pods[j].Name)
		if pi != pj {
			return !pi && pj
		}
		ri := sdknaming.AtoiLabel(pods[i].Labels[replicaKey])
		rj := sdknaming.AtoiLabel(pods[j].Labels[replicaKey])
		if ri != rj {
			return ri > rj
		}
		return pods[i].Name < pods[j].Name
	})
}
