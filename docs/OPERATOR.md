# Operator runbook

Go lifecycle controller for commercial Tarantool DB. Chart-aligned TDB APIs only — no invented promote/fence/drain Jobs.

> This runbook covers `TarantoolCluster` and its group CRs. Installation: [QUICKSTART.md](QUICKSTART.md). Architecture: [ARCHITECTURE.md](ARCHITECTURE.md). Failures: [TROUBLESHOOTING.md](TROUBLESHOOTING.md).

**Product CR graph:** `TarantoolCluster` + `TarantoolStorage` + `TarantoolRouters` (+ ops CRs `TarantoolBackup`, `TarantoolRestore`; full backup on `TarantoolCluster.spec.backup`). CE overlay: [ce.yaml](../charts/tarantool-cluster/examples/ce.yaml) (`configDelivery.type: file`).

**Architecture contract:** [ARCHITECTURE.md](ARCHITECTURE.md) (pipeline, package ownership, non-goals). This file is the ops runbook.

## Credentials

`spec.tarantool.credentials.clientUser` must use **passwordSecretRef** (Secret key). Plaintext `password` in Spec is rejected. The controller copies into owned `{instance}-tarantool-credentials` for Jobs (`TT_USER` / `TT_PASSWORD` / `routerUri`). ConfigMap `config.yml` keeps only `{{ context.*_password }}` placeholders (pod env from Secrets).

## Scale (CNPG-aligned)

Target architecture mirrors CloudNativePG:

| Layer | Role |
|-------|------|
| Operator | Orchestrates Pod/PVC/Service/Job. `ReconcileCluster` runs on every reconcile |
| Instance Manager | PID 1 in storage/router — probes (`:8083`), supervise Tarantool ([ADR](ADR_INSTANCE_MANAGER.md)) |

**Operator hygiene (shipped):**

- On Spec change: pods stamped with `instance-workloads-fp`; already-current pods are skipped. Spec-driven **recreates are budgeted (1 delete per reconcile**, replicas before primaries). The fingerprint is compared per pod. No CR-level annotation exists.
- Pod watches enqueue only on phase / deletion / key label changes (not every container-ready RV).
- `mapPod` uses a field index on `TarantoolCluster` instance (fallback full NS list if index unavailable).
- `--max-concurrent-reconciles` (chart `maxConcurrentReconciles`, default **10** — same idea as CNPG). Throughput for many CRs; raise with lifecycle CPU/RAM.
- Lifecycle `replicaCount` ≥2 = **HA only** (leader election); not horizontal reconcile scale.
- Instance Manager (`tarantool-im`): local child restart, kubelet probes, `GET /role` + `/status`. Primaries come from the discover step and the `vshard-role` label.
- Spec-driven pod replacements roll one pod at a time per replicaset. No operator hard-cap on clusters, shards or RF.

## Owns

Controller watches / owns:

- Pod, PersistentVolumeClaim, Service
- Job, CronJob, ConfigMap

Ops Jobs/CronJobs (backup, restore, bootstrap, publish, spaces, rebalance, discover) inherit **storage** `nodeSelector`/`tolerations`/`affinity`, falling back to tarantool **global** placement — same pool as storage PVC mounts. No separate `spec.jobs` scheduling API.

## Ready (role-based)

Ready requires expected storage + router Ready. Invariants:

- Never `Ready=True` with non-empty `status.unusablePVCs`
- Never `Ready=True` while rebalance phase/condition is active

## Scale-down

| Policy | Behavior |
|--------|----------|
| `Forbid` (default) | Surplus storage pods and replicasets are kept. A log line reports the blocked scale-down. No status condition is set yet |
| `Force` | Surplus deleted; config republish + rebalance via `tt replicaset vshard bootstrap` |

Annotation override: `allow-scale-down=true` on the cluster object (same effect as Force for the gate). Router pods hold no data and are always scaled down.

## PVC retention on CR delete

| `spec.pvcRetention` | Behavior |
|---------------------|----------|
| `retain` (default) | Before the TarantoolCluster finalizer is removed, strip all ownerRefs from the cluster PVCs (`data-<pod>`, `wal-<pod>`). They survive and a new cluster with the same name and topology reuses them |
| `delete` | Keep ownerRefs. GC deletes the PVCs with the cluster |

The policy is read from the `tarantool.example.org/pvc-retention` annotation on the TarantoolCluster. If PVC retention fails, the finalizer stays and the next reconcile retries. To remove retained PVCs by hand, run `kubectl delete pvc -n <namespace> -l app.kubernetes.io/instance=<name>`.

## Rolling upgrade / switchover

- Order: replicas first, designated primaries last (`replica` index 0 or `vshard-role` label).
- One pod per reconcile; **quorum** preserved in each shard (RF>1).
- Before deleting a storage **primary** (RF>1): wait for another **Ready** peer in the shard with `upstream.status == follow` (iproto probe when credentials are available).
- `primaryUpdateMethod=restart` (default): demote before primary delete is best-effort.
- `primaryUpdateMethod=switchover`: demote before primary delete is required (errors block delete).
- New leader comes from Tarantool `replication.failover: election` — no `box.ctl.promote` / fencing Jobs.
- Storage **preStop** (election): `box.ctl.demote()` via admin unix socket, then iproto fallback (`TT_ADMIN_CRED`).

## App config restart

After config publish, router/storage pods are rolled when restart-required knobs change:

- **memtx decrease** (Tarantool cannot shrink `memtx_memory` dynamically)
- **wal_mode** change (not dynamic)

Memtx **increase** updates the pod annotation only (live apply by config reload). Publish fingerprint includes all portal app knobs so live_update republishes even without topology change.

## Spaces

Job applies **name/engine** only (`box.schema.space.create`). Indexes/format/grants are API-reserved, not applied.

## Webhooks

- Validating: RF/shards constraints, etc.
- Mutating: defaults on create.
- Helm package: Secret via **genCA** (lookup on upgrade) or `webhook.certManager=true` → Issuer + Certificate + CA inject; Service + VWC/MWC.
- Optional `webhook.url` for environments where apiserver cannot reach ClusterIP (minikube `hostNetwork`).
- `failurePolicy: Fail` for both configs.

## Break-glass

Annotate CR:

```yaml
metadata:
  annotations:
    tarantool.example.org/reconciliationLoop: disabled
```

Annotate the cluster CR (`TarantoolCluster`). The operator copies the annotation to the platform `TtCluster`.

While it is set:

- `status.phase` is `ReconcilePaused` and `status.ready` is false.
- The pipeline does not run: no config publish, bootstrap, rebalance, upgrade or backup steps.
- Pods, PVCs and Services are not reconciled, so nothing is created, rolled or deleted.
- Edits to `TarantoolStorage` and `TarantoolRouters` still sync into the platform CRs, but they take effect only after the pause ends.
- `TarantoolBackup` and `TarantoolRestore` for that cluster create no Jobs. They report `ReconcilePaused` and wait. The annotation on the backup or restore CR itself pauses only that CR.
- Deleting the cluster still works, including the PVC retention step.

Remove the annotation to resume. The replicasets are requeued at once.

## TLS

Set `tls.enabled=true` on the chart. The operator mounts a Secret with the keys `tls.crt`, `tls.key` and `ca.crt` into every pod at `/etc/tarantool/tls`. Use `tls.existingSecret` for your own Secret. Without it the operator expects `<cluster>-tls-certificate`, the name cert-manager would issue. Enabled with a missing Secret is an error, not a silent plain-text cluster.

The listeners then speak TLS only, and the instances dial each other over TLS for replication and vshard. The certificate must name every instance the way the instances address each other, `<pod>.<headless service>`, for example `storages-001-0.storages-001`. The operator bootstraps vshard over TLS using the same CA.

To connect from a client in the Community Edition, put the TLS parameters in the URI: `host:3301?transport=ssl&ssl_ca_file=/etc/tarantool/tls/ca.crt`.

Turning TLS on for a running cluster does not roll its pods. Roll them yourself once the Secret exists.

## Pod template overlay

A replicaset can carry a `podTemplate` overlay. The operator builds the pod from its own defaults and merges the overlay on top, so the overlay wins for any field it sets.

| Field | Result |
|---|---|
| `nodeSelector` | Merged by key. The overlay wins on a shared key, platform keys fill the rest. |
| `tolerations` | The overlay list replaces the platform list when it sets one. |
| `affinity` | Merged field by field, the overlay wins. |
| `securityContext` | Merged field by field. The operator sets `fsGroup` only when the overlay leaves it unset. |
| `containers` | The overlay cannot remove the `tarantool` container. A patch without containers keeps the base ones. |

A change to the overlay or to the platform placement replaces the pods of that replicaset, like a StatefulSet template change.

### Rolling pods

Every spec-driven pod replacement (overlay, placement, resources, Secret switches, extras) rolls one pod at a time per replicaset. A pod is deleted only when every other pod of the replicaset is Running and Ready. The replacement must become Ready before the next pod goes. A pod that is itself down can be replaced at once, because that is the fix for it. Different replicasets roll in parallel. While a roll waits, the cluster reports `WorkloadsIncomplete`. A pod without the `podTemplateHash` annotation counts as stale.

## Metrics

Lifecycle manager exposes operator metrics on HTTPS `:8443` with authn/authz
(controller-runtime `FilterProvider`: TokenReview + SubjectAccessReview).
Scrapers need a token and `*-metrics-reader` ClusterRole binding.

The operator registers these series. The `mode` label is the owning product (`tt` when none) for cluster series and `replicaset` for the replicaset controller.

| Series | Type | Labels | Meaning |
|---|---|---|---|
| `tarantool_operator_reconcile_total` | counter | `mode`, `result` | Reconcile calls. `result` is `ok`, `requeue` or `error`. |
| `tarantool_operator_reconcile_duration_seconds` | histogram | `mode`, `result` | Wall time of one Reconcile call. |
| `tarantool_operator_cluster_phase` | gauge | `phase`, `mode` | Number of clusters in each phase. Deleted clusters leave the count. |
| `tarantool_operator_operation_total` | counter | `step`, `result` | Status reports from the pipeline. `step` is the reason, `result` is `progressing` or `failed`. A ready cluster reports `Ready` with `ok`. |
| `tarantool_operator_pod_recreate_total` | counter | `reason` | Pods deleted so the operator can recreate them. |

The operation counter increments on every pass that reports a status, so a long wait raises it on each requeue. Alert on `result="failed"` and on the rate of `reconcile_total{result="error"}`.

## Related

- [QUICKSTART.md](QUICKSTART.md) and [TROUBLESHOOTING.md](TROUBLESHOOTING.md)
- [BACKUP_RESTORE.md](BACKUP_RESTORE.md)
- [TROUBLESHOOTING.md](TROUBLESHOOTING.md) — Failure clarity: symptom → where → fix
- Source of truth: this repository
