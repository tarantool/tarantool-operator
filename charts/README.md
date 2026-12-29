# Standalone Helm charts

Two charts. Both are self-contained: the shared templates live inside each chart, so a clean clone needs no `helm dependency` step.

| Chart | Installs |
|-------|----------|
| [`tarantool-operator`](tarantool-operator/) | CRDs, the operator Deployment, RBAC, optional webhook, metrics Service and PDB |
| [`tarantool-cluster`](tarantool-cluster/) | A `TarantoolCluster` with its `TarantoolStorage` and `TarantoolRouters`, plus the client password Secret and jobs RBAC |

The cluster chart renders its manifests through `templates/multicr.yaml`. Helper templates are in the `_*.tpl` files next to it, under the `tarantool-cluster.` prefix. The operator chart keeps the generic manager templates under `tarantool-operator.base.*` and its own helpers under `tarantool-operator.*`.

## Quick start

Step by step on k3s or kind: **[docs/QUICKSTART.md](../docs/QUICKSTART.md)**.

The cluster chart needs `storage.persistence.storageClassName` and an app image. The operator chart needs the namespace of every cluster listed in `rbac.secretNamespaces`, created beforehand. The Quickstart has the exact commands.

## Feature matrix (`charts/tarantool-cluster/values.yaml`)

`values.yaml` is a **full reference** of the `tarantool-cluster` chart:

| Area | Examples |
|------|----------|
| `app` / identity | `name`, `namespace`, `nameOverride`, `fullnameOverride` |
| Images / `global.imageRegistry` / `jobsImage` | registry overrides |
| Credentials | `clientPasswordSecret` (+ `credentials.users` on TDB) |
| Topology | `config.groups.*.replicasets/instances` |
| `config.global` | log, memtx, wal, buckets, checkpoints, replication.failover |
| `storage.*` / `router.*` | persistence (`storage.persistence.dataSize`), resources, scheduling |
| `tls` | TLS |
| `spaces` / `backup.*` / `restore` | TDB only: schema Job + box backup + restore |
| `observability` / `managedServices` / `podRecovery` | Prometheus + Services + recovery |
| Policies | `pvcRetention`, `scaleDownPolicy`, `primaryUpdateMethod` |

### Observability (`observability` in product chart values)

One switch for Prometheus integration; operator still creates resources in layers (metrics Service → ServiceMonitor → PrometheusRule).

| Scenario | Values |
|----------|--------|
| Off (default) | `observability.enabled: false` |
| External/static Prometheus | `observability.enabled: true`, `serviceMonitor: false`, `prometheusRule: false` → `{name}-metrics` Service only |
| kube-prometheus-stack | `observability.enabled: true` (ServiceMonitor + PrometheusRule default on) |
| Metrics only, no alerts | `observability.enabled: true`, `prometheusRule: false` |

Legacy `managedServices.metrics` / `serviceMonitor` / `prometheusRule` toggles still work if set explicitly.

Safe defaults keep optional features **off**. Overlays: `examples/`. Install walkthrough: **[docs/QUICKSTART.md](../docs/QUICKSTART.md)**.

## CRD install + upgrade

CRDs are applied from `files/crds/` via `templates/crd.yaml` (values `crds.install`, default `true`). That way **`helm upgrade` updates the CRD**, unlike Helm’s special `crds/` folder (install-only).

`crds.keep: true` sets `helm.sh/resource-policy: keep` so `helm uninstall` does not delete the CRDs (and wipe all `TarantoolCluster` / `TtCluster` CRs).

After `make generate` (emits TDB CRDs):

```bash
make charts-sync-crd
```

Out-of-band apply (when `crds.install=false`):

```bash
make charts-apply-crd
```

### One-time adopt (upgrading from older chart that used `crds/`)

If the CRD was installed by Helm’s install-only `crds/` path, the first upgrade that manages it via templates may fail with ownership errors. Annotate once, then upgrade:

```bash
RELEASE=tarantool-op
NS=tarantool-system
kubectl annotate crd tarantoolclusters.tarantool.example.org \
  meta.helm.sh/release-name="$RELEASE" \
  meta.helm.sh/release-namespace="$NS" --overwrite
kubectl label crd tarantoolclusters.tarantool.example.org \
  app.kubernetes.io/managed-by=Helm --overwrite
helm upgrade "$RELEASE" ./charts/tarantool-operator -n "$NS"
```

## Registry defaults

Chart defaults use short names (`tarantool-operator:dev`, `tarantool-app:dev`, `tarantool-jobs:dev`) for kind. For stage registry:

```bash
helm upgrade --install tarantool-op ./charts/tarantool-operator -n tarantool-system --create-namespace \
  --set image.repository=registry.example.com/tarantool-operator \
  --set image.tag=v0.1.0 \
  --set jobsImage.repository=registry.example.com/tarantool-jobs \
  --set jobsImage.tag=v0.1.0
```
