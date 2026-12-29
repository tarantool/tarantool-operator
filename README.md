# Tarantool operator

A Kubernetes operator for [Tarantool](https://www.tarantool.io/) Community Edition 3.x. It runs sharded clusters (vshard routers and storages), publishes the Tarantool 3 configuration, bootstraps vshard, rolls pods safely and runs backups and restores as Jobs.

It targets Tarantool CE only. It needs no closed-source component: no Enterprise config storage, no cluster manager, no proprietary image.

Status: early. The end-to-end run covers a one-router, one-storage cluster on k3s. See [Limits](#limits) before relying on it.

## What it does

- **Topology.** Declare shards and replicas. The operator creates one `TtReplicaset` per shard and one pod per instance. There is no StatefulSet.
- **Configuration.** It renders a Tarantool 3 `config.yml` from the cluster spec, validates it against the Tarantool schema, and delivers it as a ConfigMap and Secret that the pods mount.
- **Bootstrap.** It runs `vshard.router.bootstrap()` once the router answers, and enables `replication.autoexpel` for storages afterwards.
- **Rolling changes.** A change to resources, placement or the pod template replaces pods one at a time per replicaset and waits for the replacement to be Ready.
- **Safety.** Scale-down of storage is blocked by default. PVCs are retained on delete by default. A `reconciliationLoop: disabled` annotation freezes the cluster, including backups and restores.
- **Backups and restores.** `TarantoolBackup`, `TarantoolRestore` and a scheduled box backup run as Jobs against S3-compatible storage.
- **Observability.** `status.phase`, conditions, `status.failure` with a fix hint, and Prometheus metrics `tarantool_operator_*`.

## Install

You need a Kubernetes cluster, `kubectl` and `helm`. Images are built from this repository:

```bash
make images CONTAINER_TOOL=podman IMAGE_REGISTRY=ghcr.io/<you>/ IMAGE_TAG=0.1.0
```

Push them, or load them into a local cluster. [docs/QUICKSTART.md](docs/QUICKSTART.md) walks through k3s and kind step by step, including a minimal cluster.

```bash
kubectl create namespace tarantool-demo
helm upgrade --install tarantool-operator ./charts/tarantool-operator \
  -n tarantool-system --create-namespace \
  --set image.repository=ghcr.io/<you>/tarantool-operator --set image.tag=0.1.0 \
  --set jobsImage.repository=ghcr.io/<you>/tarantool-jobs --set jobsImage.tag=0.1.0 \
  --set rbac.secretNamespaces[0]=tarantool-demo

helm upgrade --install demo ./charts/tarantool-cluster -n tarantool-demo \
  -f charts/tarantool-cluster/examples/minimal.yaml \
  --set image.repository=ghcr.io/<you>/tarantool-app --set image.tag=0.1.0 \
  --set storage.persistence.storageClassName=<your StorageClass>
```

`storage.persistence.storageClassName` is required. The operator does not assume a default StorageClass. List the choices with `kubectl get storageclass`.

## Images

| Image | Built from | Contains |
|---|---|---|
| `tarantool-operator` | `Dockerfile` | the manager and the instance manager (`/tarantool-im`) |
| `tarantool-jobs` | `Dockerfile.jobs` | `tt`, `kubectl`, `rclone` for backup, restore and bootstrap Jobs |
| `tarantool-app` | `Dockerfile.tarantool` | a reference app image: Tarantool CE with the vshard, crud and metrics rocks, pinned to released versions |

Bring your own app image if the application needs more. The contract: Tarantool at `/usr/bin/tarantool`, and the Lua modules named in `config.groups.*.roles`.

## Documentation

- [docs/QUICKSTART.md](docs/QUICKSTART.md): a cluster on k3s or kind, and how to check it works
- [docs/OPERATOR.md](docs/OPERATOR.md): runbook: scale, upgrade, pause, metrics
- [docs/TROUBLESHOOTING.md](docs/TROUBLESHOOTING.md): failure reasons and what to do
- [docs/BACKUP_RESTORE.md](docs/BACKUP_RESTORE.md), [docs/EXTERNAL_REPLICATION.md](docs/EXTERNAL_REPLICATION.md)
- [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) and the ADRs it links
- [charts/README.md](charts/README.md): chart values
- [QUALITY.md](QUALITY.md): how to run the checks

## Limits

- The end-to-end run (`make e2e-k3s`) covers a fresh cluster, a rolling change, the pause annotation and iproto TLS with a bring-your-own certificate, on one router and one storage instance. A one-shot backup to an S3 endpoint is covered too. A restore on a running cluster is covered too, see [docs/BACKUP_RESTORE.md](docs/BACKUP_RESTORE.md). External replication, failover and multi-replica rolls are covered by unit tests only.
- The Dockerfiles build and the end-to-end run installs the images they produce. They have not run in CI yet.
- The operator ships no metrics exporter for Tarantool itself. `roles.metrics-export` belongs to the Enterprise distribution and is not in the open `metrics` rock, so the chart no longer lists it. Expose application metrics from the application image.
- The API group is the placeholder `tarantool.example.org` and the Go module is `tarantool-operator`. Both change before a release.

## Development

```bash
make test          # unit tests
make check         # vet, tests, race, lint, arch-lint, CRD check, vulncheck
make charts-lint-ci
make e2e-k3s       # needs a cluster, see test/e2e/k3s.sh
```

## License

BSD 2-Clause, the license Tarantool uses. See [LICENSE](LICENSE).
