# pkg/sdk/workload

Pod / PVC / Service materialization without StatefulSet. Called from [`pipeline`](../pipeline/pipeline.go) phase 2 (`ReconcileAll`).

**Config reconcile** (ConfigMap, publish, bootstrap, restart) lives in [`pkg/sdk/config`](../config/README.md). Methods on `workload.Reconciler` that delegate to config are **compatibility facades** — prefer `config.Reconciler` in new code.

## Subdomains

| Area | Files | Entry points |
| --- | --- | --- |
| **Orchestration** | [`reconcile.go`](reconcile.go), [`reconcile_cluster.go`](reconcile_cluster.go) | `ReconcileAll`, `ReconcileCluster` |
| **Storage** | [`storage.go`](storage.go), [`replicaset.go`](replicaset.go), [`replicaset_ensurer.go`](replicaset_ensurer.go) | Shard/replica Pods + PVCs |
| **Router** | `router.go` | Router Pods |
| **Credentials** | [`credentials.go`](credentials.go) | Platform credential Secret |
| **Managed Services** | [`network_facade.go`](network_facade.go) | Headless / access Services |
| **PDBs** | [`pdb.go`](pdb.go) | PodDisruptionBudgets |
| **Spec / templates** | [`spec.go`](spec.go), [`podtemplate_pvc.go`](podtemplate_pvc.go), [`app_pod.go`](app_pod.go) | Pod spec builders |
| **Labels / observe** | [`meta/`](meta/), [`observe.go`](observe.go), [`workloads_fp.go`](workloads_fp.go) | Shared with `config` |
| **Recovery** | [`recovery_facade.go`](recovery_facade.go) | PVC replace / pod bounce gates (pipeline pre-workload) |
| **Instance Manager** | [`instance_manager.go`](instance_manager.go) | Sidecar injection |
| **Ensurers** | [`cluster_ensurer.go`](cluster_ensurer.go), [`ensurer.go`](ensurer.go) | TT cluster / replicaset wrappers |
| **Compat exports** | [`export.go`](export.go) | Meta re-exports + config facades |

## ReconcileAll order

Inside `ReconcileCluster` (cluster-wide):

```text
credentials → cluster ConfigMap/Secret → services → PDBs
```

Then per replicaset (multi-CR): storage and/or router Pods via `ReplicasetEnsurer`.

## Dependencies

- **`cluster.Handle`** — all public APIs take Handle.
- **`workload/meta`** — label keys shared with [`config`](../config/README.md) (documented coupling).
- **`config`** — only via facade in `export.go` / `ReconcileCluster`; do not add new config logic here.

## Related

- [`../ARCHITECTURE.md`](../ARCHITECTURE.md) — decision tree
- [`../pipeline/README.md`](../pipeline/README.md) — when workloads run
- [`../config/README.md`](../config/README.md) — config.yml render/publish
