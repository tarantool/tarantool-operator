# Backup and restore

> **Status.** A one-shot `TarantoolBackup` and a `TarantoolRestore` on a running cluster are verified end to end on a real cluster: the backup writes the snapshot, the xlog and the manifest to S3, and a restore after a data change brings the backed up rows back. Scheduled backups through `TarantoolCluster.spec.backup`, restores of several shards and create-time restore have not been run on a real cluster.

While a restore runs the cluster carries the annotation `tarantool.example.org/restore-in-progress`. The storage replicasets create no pod while it is set, because the restore deletes the storage pods and its Jobs mount their volumes. The operator removes the annotation when every member Job has succeeded. After a failed member Job it stays set on purpose: a half-restored volume must not go to a starting pod. Read the member Job logs to find the cause. To start the storage anyway, delete the annotation from the `TtCluster`. Retrying a failed restore from the `TarantoolRestore` has not been tried.

**Canonical product model: full-only** — `box.backup` on storage masters → one S3 run (CSI-safe via pod exec / stop-then-mount).

Shared fields: `destination`, `s3SecretRef`. Full backup lives on `TarantoolCluster.spec.backup`; one-shot backup and restore use ops CRs (same SDK backup pipeline via `TtCluster` aggregate).

## Ops CR kinds

Helm cluster charts render restore (and ad-hoc backup) as separate CRs; scheduled full backup is on `TarantoolCluster.spec.backup`:

| Capability | Kind | Notes |
|------------|------|--------|
| Full backup (scheduled) | `TarantoolCluster.spec.backup` | CronJob via pipeline post-step |
| One-shot backup | `TarantoolBackup` | ad-hoc Job, once per generation of the spec: a finished backup does not run again, editing the spec starts a new one |
| Restore | `TarantoolRestore` | fingerprint annotations on `TtCluster` |

Example (Helm-generated `spec.backup` on `TarantoolCluster`):

```yaml
apiVersion: tarantool.example.org/v1alpha1
kind: TarantoolCluster
metadata:
  name: demo
spec:
  backup:
    enabled: true
    destination: s3://my-backups/demo
    s3SecretRef: demo-s3-backup
    schedule: "0 22 * * *"
    retention: 7
```

Chart values map into `TarantoolCluster.spec.backup` / `TarantoolRestore` via `backup` / `restore` keys in cluster chart values.

Legacy top-level `enabled` / `schedule` / `retentionCount` still work when `boxBackup` is unset (they map to `boxBackup`). Fields `hotMemtx`, `replicaCold`, `walContinuous` are ignored — operator deletes any old CronJobs for those modes.

## S3 Secret and URL style

Jobs mount `s3SecretRef` via `envFrom` and pass settings to rclone (`--s3-env-auth`).

| Style | When | Secret keys |
|-------|------|-------------|
| **Path-style** `endpoint/bucket/key` | MinIO, many on-prem / Ceph RGW | `RCLONE_S3_ENDPOINT`, `RCLONE_S3_PROVIDER=Minio`, `RCLONE_S3_FORCE_PATH_STYLE=true` |
| **Virtual-hosted** `bucket.endpoint/key` | AWS S3 and many clouds | `AWS_REGION`, `RCLONE_S3_PROVIDER=AWS`, `RCLONE_S3_FORCE_PATH_STYLE=false` |

Aliases `AWS_S3_FORCE_PATH_STYLE` / `S3_FORCE_PATH_STYLE` are accepted. If unset, scripts default to **path-style** (private endpoints). Credentials: `AWS_ACCESS_KEY_ID` / `AWS_SECRET_ACCESS_KEY` (or `RCLONE_S3_ACCESS_KEY_ID` / `RCLONE_S3_SECRET_ACCESS_KEY`).

The bucket must exist: the scripts never create it, so credentials that may only write objects work. Set `RCLONE_S3_NO_CHECK_BUCKET=false` in the Secret to restore the old behavior.

Object **key** layout under `destination` is independent of URL style (see below).

## Backup CronJob

Scripts live in ConfigMap `{instance}-backup-scripts`. Artifact layout under `$destination/runs/<id>/…` + `latest-box.json`.

Example:

```yaml
spec:
  backup:
    destination: s3://my-backups/demo
    s3SecretRef: demo-s3-backup
    boxBackup:
      enabled: true
      schedule: "0 22 * * *"
      retentionCount: 10
```

Assert: `kubectl get cronjob -l app.kubernetes.io/instance=<instance> | grep backup-box`.

Backup CronJob is an **orchestrator** (no storage PVC mounts). It creates **one Job per target member**. Member Jobs are **CSI-safe**: they do **not** mount storage PVCs (RWO / lvm-localpv cannot co-mount while storage is running). Instead: `box.backup` over the network, copy via `kubectl exec` into the storage Pod that already holds the volume, then `rclone` to object storage.

`s3://$bucket[/optional-prefix]/runs/<runId>/storage-{s}-{r}/…` (+ `…-wal/`), pointers `latest-box.json`.

**S3_PREFIX is empty by default** — `spec.backup.destination` is already the folder (`s3://bucket/my-cluster`).

Legacy monolithic `*.tar.gz` and older `box/runs/…` layouts remain readable by restore.

Jobs SA needs `pods/exec` (cluster chart Role). Restore still mounts PVCs after storage pods are stopped.

## `spec.restore` → per-member Jobs

**Create-from-restore** (portal model): operator first raises an empty cluster (storage PVCs + pods; publish/bootstrap deferred), then deletes storage pods and creates `{instance}-restore-{generation}-{shard}-{replica}` — each mounts one member's PVCs. After drain (Bound PVCs, no storage pods) restore proceeds to member Jobs without recreating empty storage. While member Jobs run, workloads stay blocked so storage is not recreated mid-restore. Status `restoreJob` shows the generation prefix `{instance}-restore-{generation}`.

**Restore on a live cluster** skips the empty-cluster wait (PVCs/pods already exist) and goes straight to stop + member Jobs.

| Field | Required | Notes |
|-------|----------|--------|
| `enabled` | yes | Runs until fingerprint annotation matches |
| `destination` | or inherit | Defaults to `spec.backup.destination` |
| `s3SecretRef` | or inherit | Defaults to `spec.backup.s3SecretRef` |
| `archive` | no | Object key (may include `box/`…); empty → latest by `kind` |
| `kind` | no | `auto` (default) \| `box` \| `hot-memtx` \| `replica-cold` \| `full` (restore reads legacy archives; only `box` is scheduled) |
| `includeWal` | no | Overlay `wal/` prefix after base archive (default true) |

Fingerprint annotation:

`tarantool.example.org/restore-fingerprint` = `dest|secret|archive|kind|includeWal`

On Job success the operator patches that annotation; storage pods are recreated by the next reconcile.

### Post-restore credentials

A snapshot keeps **donor password hashes**. After storage comes back, create-from-restore wires **new** cluster Secrets (`TT_*_CRED`) into pods, but box auth still mismatches until passwords are force-applied.

Before bootstrap the operator runs a one-shot Job `{cluster}-restore-creds-{generation}` (`job=restore-creds`): local console on `storage-0-0` → `box.ctl.promote` (when RO) → `passwd` for admin / Spec client user / `Spec.credentials.users`. Success is recorded as:

`tarantool.example.org/restore-creds-fingerprint` = same value as `restore-fingerprint`

Failed Job is deleted and recreated on the next reconcile (no separate retry annotation). Logs:

```bash
kubectl logs -l tarantool.example.org/job=restore-creds -n <ns>
```

**Failed S3 member Job recovery:** annotate the CR:

```yaml
metadata:
  annotations:
    tarantool.example.org/restore-retry: "<same fingerprint>"
```

Controller deletes the Failed Job and recreates it (annotation cleared). Alternately bump CR generation / change fingerprint fields.

Example:

```yaml
spec:
  restore:
    enabled: true
    destination: s3://my-backups/demo
    s3SecretRef: demo-s3-backup
    kind: box
    includeWal: true
```

Assert: member Jobs `{instance}-restore-<generation>-*` Succeeded; `restore-fingerprint` set; restore-creds Succeeded; storage pods Ready again.

VolumeSnapshot (CSI) is a future optional mode for cloud StorageClasses with snapshot support — not used on local-path.

## Layout

| | Operator CronJob/Job |
|--|----------------------|
| Pods | `storages-{NNN}-{replica}` (shard number from 1, replica from 0) |
| PVCs | `data-…` (+ `wal-…` when enabled) |
| Mount | backup member Job: none (exec into storage); restore member Job: PVC after stop |
| Archive dirs | `runs/<id>/storage-{shard}-{replica}` (+ `…-wal`); legacy tar `storage-{shard}-{replica}` |
| Auth | `{instance}-tarantool-credentials` (`TT_USER`/`TT_PASSWORD`) |
| Restore stop | operator deletes storage pods before member Jobs |
| Ownership | Go lifecycle CronJobs + member Jobs |

Prefer CR `spec.backup` / `spec.restore` for scheduled and create-time restore.

### Create-time restore

Set CR `spec.restore` on the cluster (archive / destination / `s3SecretRef`). Empty `archive` → latest under `destination`.

Flow: raise empty storage PVCs/pods (publish/bootstrap deferred) → delete storage → per-member restore Jobs → recreate storage → **restore-creds** → publish/bootstrap and continue lifecycle.

## Jobs image

Same `--jobs-image` as bootstrap/publish (tt + rclone + kubectl).

## Related

- Operator API: `BackupSpec` / `RestoreSpec` in `operators/tarantool/api/v1alpha1`
- SDK: `pkg/sdk/backup`, `pkg/sdk/ops` (restore early)
