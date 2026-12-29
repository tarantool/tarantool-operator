# Quality

## Run the checks

```bash
make test            # unit tests
make check           # generate, vet, tests, race, glint, golangci-lint, arch-lint, CRD check, govulncheck
make charts-lint-ci  # helm lint, every example renders, the WAL and storage class guards
make verify-crd      # generated CRDs are committed and current
make verify-open     # no closed-source or corporate reference in the tree
```

`make generate` rewrites the CRDs and their copies in the operator chart. Commit the result.

## What each gate catches

| Gate | Catches |
|---|---|
| `go vet`, `golangci-lint` | correctness, context propagation, security patterns, complexity, duplication |
| `go test -race` | data races in the controllers and the workload layer |
| `glint` | long or nested functions, duplicate blocks, naming, error masking |
| `make archlint` | layer rules: the SDK never imports a product or platform package |
| `make verify-crd` | a changed API type whose generated CRD was not committed |
| `make verify-open` | a closed or corporate reference sneaking back in |
| `govulncheck` | known vulnerabilities on the real import paths |
| `make charts-lint-ci` | chart renders, example values, a WAL volume without `wal.enabled`, the required storage class |

Advisory targets: `make lint-paranoid` (all linters), `make nilaway`, `make fuzz`, `make mutation`, `make test-stress`.

## Layout under test

| Path | Role |
|---|---|
| `operators/tarantool/` | product CRs: adapt, controllers, webhooks, validation |
| `operators/tt/` | platform CRs: `TtCluster` and `TtReplicaset` controllers |
| `pkg/sdk/` | the engine: pipeline, workload, config, backup, lifecycle, k8scheck |
| `cmd/manager`, `cmd/instance-manager` | entry points |

## Tests that prove a behavior

A fix comes with a test that fails without it. The usual proof is a mutation: remove the fix, see the test fail, restore it. Fake-client tests use `interceptor.Funcs` to inject errors and to count calls. The test fixtures reset the delete budget on every reconcile, as production does, because a long-lived reconciler in a test hides rolling bugs.

## End-to-end

```bash
E2E_CONTEXT=<kube context> make e2e-k3s
```

`test/e2e/k3s.sh` installs the operator and the minimal cluster, then checks these scenarios: a fresh cluster becomes Ready with every vshard bucket known, a resources change replaces the pod and it comes back Ready, the pause annotation holds a change back, a cluster with iproto TLS is bootstrapped over TLS and refuses a plain connection, the crud example from `examples/ce.yaml` runs on the reference app image, and a one-shot `TarantoolBackup` writes the snapshot and the manifest to an S3 endpoint that rclone serves, after which a `TarantoolRestore` brings the backed up rows back, a scheduled backup on the cluster spec runs and writes to S3, a restore of two shards brings each shard's own rows back, and a roll of one shard with three replicas takes at most one pod down at a time and ends with one writable leader and a row replicated to every pod. A mutation check proved the roll scenario: with the roll gate disabled it fails with "2 of 3 storage pods were not Ready at once". Select scenarios with `SCENARIOS="fresh_cluster tls"`. It removes its namespaces and the CRDs it installed. It needs an explicit `E2E_CONTEXT` so it never targets a cluster by accident.

Image sources, set with `E2E_IMAGES`: `build` runs `make images`, `offline` builds from local binaries and local vshard and metrics sources, `none` uses images already in the cluster.
