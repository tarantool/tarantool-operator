# Troubleshooting

Start with the status of the platform object:

```bash
kubectl -n <ns> get ttcluster <name> -o yaml        # status.phase, conditions, failure
kubectl -n <ns> get tarantoolclusters,ttreplicasets,pods,pvc
kubectl -n <operator ns> logs deploy/tarantool-operator-lifecycle
```

`TarantoolCluster.status` mirrors the phase, `ready` and `failure` of the `TtCluster`.

## status.failure

When a pipeline step fails, the cluster phase is `Failed` and `status.failure` holds a reason, the message, a fix hint, and sometimes the object it concerns. The block clears when the cluster makes progress again.

| Reason | Raised by | What to do |
|---|---|---|
| `InvalidConfig` | the config does not pass the Tarantool schema | Correct `spec.config` at the key path in the message. A schema error blocks the publish. |
| `ConfigError` | config publish, credentials or bootstrap | Read the message and the operator log, then the ConfigMap and the Jobs: `kubectl get jobs -l app.kubernetes.io/instance=<cluster>`. |
| `RestoreError` | a restore step | Read the restore Job log, then check `spec.restore` and the S3 Secret. |
| `RecoveryFailed` | PVC replace or pod recovery | List the PVCs. Look for a `Lost` or unusable one. Replace it with the pvc-replace annotation or restore from a backup. |
| `WorkloadFailed` | creating or updating cluster objects or pods | A config schema error means correcting `spec.config`. Otherwise describe the pod or PVC the message names, then check the StorageClass, tolerations and resources. |
| `PostConfigError` | rebalance, upgrade, discovery or backup | Read the logs of the bootstrap, rebalance and discover Jobs. |
| `AddonFailed` | spaces, backup schedule or external replication | Check `spec.backup`, `spec.spaces`, `spec.externalReplication` and the matching Job or CronJob. |

The reasons are API. Alert on them by name.

## Symptoms

### The chart says storageClassName is required

The operator never assumes a default StorageClass. Set `storage.persistence.storageClassName`, or `persistence.data.storageClassName` on the `TarantoolStorage`. List the choices with `kubectl get storageclass`.

### helm fails with `namespaces "<ns>" not found` on a Role

`rbac.secretNamespaces` creates a Role in each namespace it lists. Create those namespaces first.

### Pods crash with `Unable to find instance ... in the group/replicaset/instance topology`

The instance name the pod starts with is not in the config. The operator names pods `<group>-<NNN>-<ordinal>`, for example `storages-001-0`. Replicaset and instance names you declare in `config.groups` are mapped onto those names by position, so this error means the config was edited by something other than the operator, or an overlay under `config.replicasets` or `config.instances` uses other names. Use the operator names there.

### The cluster is Ready but the router reports unknown buckets

Right after the bootstrap the router learns the buckets in batches. Wait a few seconds. If `unknown` stays high, the bootstrap did not run. Look for `vshard bootstrap is not ready, will retry` in the operator log. The usual causes are a router pod that is not reachable at `routers-001-0.routers-001.<ns>.svc.cluster.local:3301` and a client password the operator cannot read.

### Progressing stays True

The pipeline names the step in the `Progressing` condition reason: `Bootstrapping`, `Restoring`, `WorkloadsIncomplete` and others. `WorkloadsIncomplete` means a roll is waiting for a replacement pod to become Ready. Describe that pod.

### The phase is ReconcilePaused

The `tarantool.example.org/reconciliationLoop: disabled` annotation is set on the cluster, or on the backup or restore CR. Remove it to resume.

### Storage pods are not created and the cluster has `restore-in-progress`

A restore holds the storage on purpose: it deleted the pods and its Jobs mount their volumes. Look at the restore Jobs: `kubectl get jobs -l app.kubernetes.io/instance=<cluster>`. When every member Job succeeds the annotation goes away and the pods start. After a failed Job it stays, so a half-restored volume is not handed to a pod. To start the storage anyway, remove `tarantool.example.org/restore-in-progress` from the `TtCluster`.

### A storage pod does not go away after scaling down

By default `scaleDownPolicy` is `Forbid` and surplus storage pods are kept because they hold data. Routers always scale down. See the scale-down section of [OPERATOR.md](OPERATOR.md) for how to allow a scale-down.

### A pod `exists and is not controlled by replicaset`

A pod with the name the operator wants already exists and another owner controls it. The operator will not adopt or delete it. Remove or rename that pod.

### config schema errors mention replication/autoexpel

This was a defect in early builds, which rendered `replication.autoexpel` as a list. Upgrade the operator.

## Metrics

See the metrics table in [OPERATOR.md](OPERATOR.md). `tarantool_operator_cluster_phase` shows how many clusters are in each phase. `tarantool_operator_reconcile_total{result="error"}` counts failed reconciles.
