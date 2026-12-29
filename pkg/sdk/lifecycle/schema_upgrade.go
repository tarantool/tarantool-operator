package lifecycle

import (
	"context"
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"tarantool-operator/pkg/sdk/cluster"
	"tarantool-operator/pkg/sdk/config"
	"tarantool-operator/pkg/sdk/instance"
	"tarantool-operator/pkg/sdk/iproto"
	"tarantool-operator/pkg/sdk/objectutil"
	"tarantool-operator/pkg/sdk/platform"
	"tarantool-operator/pkg/sdk/tt"
)

// ConditionSchemaUpgrade is set on TtCluster while box.schema.upgrade is pending.
const ConditionSchemaUpgrade = "SchemaUpgrade"

const msgSchemaUpgradeWaitStorageImage = "waiting for all storage pods on new image before schema upgrade"

// SchemaUpgradeResult describes one-shot box.schema.upgrade on the cluster leader.
type SchemaUpgradeResult struct {
	Done       bool
	InProgress bool
	Message    string
}

// SchemaUpgradeManager runs box.schema.upgrade() once per desired app image fingerprint.
type SchemaUpgradeManager struct {
	Client client.Client
}

// Reconcile upgrades schema on a storage primary when the app image changed and all pods match.
func (m *SchemaUpgradeManager) Reconcile(ctx context.Context, h *cluster.Handle, upgradeDone bool) (SchemaUpgradeResult, error) {
	res := SchemaUpgradeResult{}
	if m == nil || m.Client == nil || h == nil || !upgradeDone {
		return res, nil
	}
	desired := strings.TrimSpace(h.Plat.Images.App)
	if desired == "" {
		res.Done = true
		return res, nil
	}
	if schemaUpgradeAlreadyApplied(h, desired) {
		res.Done = true
		res.Message = "schema upgrade already applied for image"
		return res, nil
	}

	primary, wait, err := findSchemaUpgradePrimary(ctx, m.Client, h, desired)
	if err != nil {
		return res, err
	}
	if wait != nil {
		res.InProgress = true
		res.Message = wait.Message
		return res, nil
	}

	user := tt.ClientUserName(h.Plat.Credentials)
	pass, err := config.ResolveClientPassword(ctx, m.Client, h)
	if err != nil {
		return res, err
	}
	tlsCfg, err := iproto.LoadTLS(ctx, m.Client, h)
	if err != nil {
		return res, err
	}
	defer tlsCfg.Release()
	var tls *iproto.TLSConfig
	if tlsCfg != nil && tlsCfg.Enabled {
		tls = tlsCfg
	}
	if err := iproto.SchemaUpgradePrimary(ctx, h, primary, user, pass, tls); err != nil {
		return res, err
	}
	if err := patchSchemaUpgradeFP(ctx, m.Client, h.Object, desired); err != nil {
		return res, err
	}
	res.Done = true
	res.Message = fmt.Sprintf("box.schema.upgrade on %s", primary.Name)
	return res, nil
}

func schemaUpgradeAlreadyApplied(h *cluster.Handle, desired string) bool {
	return h.Object != nil && h.Object.GetAnnotations() != nil &&
		h.Object.GetAnnotations()[platform.AnnSchemaUpgradeFP] == desired
}

type schemaUpgradeWait struct {
	Message string
}

func findSchemaUpgradePrimary(ctx context.Context, c client.Client, h *cluster.Handle, desired string) (*corev1.Pod, *schemaUpgradeWait, error) {
	snap, err := instance.Discover(ctx, c, h)
	if err != nil {
		return nil, nil, err
	}
	for name, mem := range snap.ByName {
		if mem.Role != instance.RoleStorage || !snap.IsPrimary(name) {
			continue
		}
		if mem.Pod.Status.Phase != corev1.PodRunning {
			return nil, &schemaUpgradeWait{Message: msgSchemaUpgradeWaitStorageImage}, nil
		}
		if len(mem.Pod.Spec.Containers) == 0 || mem.Pod.Spec.Containers[0].Image != desired {
			return nil, &schemaUpgradeWait{Message: msgSchemaUpgradeWaitStorageImage}, nil
		}
		pod := mem.Pod
		return &pod, nil, nil
	}
	return nil, &schemaUpgradeWait{Message: "waiting for storage primary"}, nil
}

func patchSchemaUpgradeFP(ctx context.Context, c client.Client, obj client.Object, fp string) error {
	if obj == nil {
		return nil
	}
	cur, err := objectutil.DeepCopy(obj)
	if err != nil {
		return err
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(cur), cur); err != nil {
		return err
	}
	base, err := objectutil.DeepCopy(cur)
	if err != nil {
		return err
	}
	ann := cur.GetAnnotations()
	if ann == nil {
		ann = map[string]string{}
	}
	ann[platform.AnnSchemaUpgradeFP] = fp
	cur.SetAnnotations(ann)
	return c.Patch(ctx, cur, client.MergeFrom(base))
}
