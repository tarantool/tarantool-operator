# Tarantool CE operator: design

Date: 2026-10-02
Status: approved design, implementation not started

## Goal

Build an open-source Kubernetes operator for Tarantool Community Edition 3.x.
It is derived from tdb-operator (an internal operator for the commercial TarantoolDB product).
It must not depend on any closed-source input: code, image, binary, registry or Tarantool Enterprise feature.

## Decisions

| Topic | Decision |
|-------|----------|
| Scope | Everything in tdb-operator that works on CE, minus the closed parts |
| Approach | Prune and rename the existing code. Collapse layers later only if worthwhile |
| Operand image | Bring your own app image is the contract. A reference Dockerfile in the repo is used by the demo and tests |
| Identity | Placeholders: Go module `tarantool-operator`, API group `tarantool.example.org`. One search-and-replace at publish time |
| History | New repo without the tdb-operator history. It carries internal ticket ids and author data |
| License | Open. Needs a choice and confirmation that the code may be opened. No LICENSE file until then |

## What stays

- Multi-CR API: cluster, storage and routers CRs, plus backup and restore CRs.
  They sync into the internal platform CRs `TtCluster` and `TtReplicaset`.
- Pod-per-instance model with stable labels. No StatefulSet.
- Instance Manager as PID 1, injected by an init container from the operator image.
- File-based config through a ConfigMap, config reload and rolling restart.
- vshard bootstrap and rebalance Jobs, primaries discovery, rolling upgrade (replicas first).
- PVC retention, PVC replace, pod recovery, managed Services, PDB, metrics.
- Backup to S3 with `box.backup` and rclone, restore with credential reset.
- Spaces Job, external replication, outbound trust bundle.
- Status phases, `status.failure` with fix hints, webhooks, the pause annotation.
- A plain Tarantool cluster without vshard (empty router and storage roles).
- iproto TLS with a managed or bring-your-own certificate Secret. The planned removal was cancelled
  after a test on Tarantool CE 3.9.0 (see "Facts verified on CE 3.9.0").

## What goes

- TQE and TCS: operators, managers, charts, CRDs.
- The CE/EE edition layer: registry and EE hooks.
- Centralized config delivery: etcd and Tarantool `config.storage`, integrity signing.
  The `go-discovery` watch and drift code. The `go-storage` dependency. These need Tarantool EE.
- TCM: pods, Secret, Service and the `tcm` values. It is a closed binary.
- Corp pieces: RedOS Dockerfile and corp yum repo, `.gitlab-ci.yml`, the stand scripts,
  the `vk.team` domains and registry defaults, the Russian docs.

## What changes

- Fix the pipeline cast that skips the config phase on the multi-CR path.
  `operators/tt/controller/cluster_pipeline.go` passes a `*workload.ClusterEnsurer` as `Workloads`.
  `pkg/sdk/pipeline/pipeline_steps.go` casts it with `.(*workload.Reconciler)`.
  The cast fails for the wrapper type, `wr` is nil, and publish, bootstrap and post-config never run.
  CE needs the vshard bootstrap, so the fix is mandatory.
  The fix adds `workload.ReconcilerOf`, which unwraps `*ClusterEnsurer` for the recovery, config and post-config phases. `ReconcileAll` keeps running on the original ensurer, because the wrapper deliberately reconciles cluster-wide objects only.
  A regression test fails if the config phase is skipped.
- Bootstrap is an operator-run Job. It no longer needs the `app.vshard_bootstrapper` module from the TDB image.
- Defaults point to public images: `tarantool/tarantool` as the base and a jobs image
  (`tt`, `rclone`, `kubectl`, all open source) built from this repo.
- The operator renders a fixed all-zero cluster id for TCM. That code goes away with TCM.

## Layout

```text
cmd/manager              one operator binary (no -ce/-ee/-tqe/-tcs variants)
cmd/instance-manager     PID 1 in pods, injected by an init container
operators/tarantool      product CRs, adapt, hooks, validate, webhook, addons
operators/tt             platform CRs (TtCluster, TtReplicaset) and pipeline runner
pkg/sdk                  shared control loop, trimmed to the kept packages
charts/                  tarantool-operator, tarantool-cluster
build/                   Dockerfile (operator), Dockerfile.jobs, Dockerfile.tarantool (reference)
```

The directory structure of tdb-operator is kept, so the move stays mechanical and the tests keep working.

## API

Product kinds are renamed from `Tdb*` to `Tarantool*`:
`TarantoolCluster`, `TarantoolStorage`, `TarantoolRouters`, `TarantoolBackup`, `TarantoolRestore`.
`TtCluster` and `TtReplicaset` stay as internal platform CRDs.

## Charts

The two library subcharts (`tarantool-base-operator`, `tarantool-base-app`) are folded into the two real charts.
They exist to share templates across four products. With one product they cause stale vendored `.tgz` failures
(missing `pdb` and `multicrManifests` templates).
One chart per concern. No `helm dependency update` step.

## Data flow

1. Apply the CRs through Helm or directly. The webhook validates them with CE rules only.
2. The product controllers sync the CR graph into `TtCluster` and `TtReplicaset`.
3. The `TtCluster` controller builds the `Handle` and runs the pipeline:
   restore early, workloads, config, post-config, addons.
4. The file-delivery path writes the ConfigMap. The vshard bootstrap Job runs once the pods are ready.
   Then the post-config steps run: rolling restart, upgrade, rebalance, discover, backup.
5. Status and `status.failure` hints are patched at each step.

## Error handling

The existing model stays:

- A failure catalog with reason, message and fix text.
- `Ready` is never true while PVCs are unusable or a rebalance is running.
- The pause annotation `reconciliationLoop=disabled` is the escape hatch.

## Verification

### Proving there are no closed inputs

A make target `verify-open`, run by CI on every change:

- Grep the tree for corp domains (`corp.mail.ru`, `devmail.ru`, `vk.team`, `vkcs`, `vkteam`),
  the RedOS and corp registry names, `app.vshard_bootstrapper`, `/app/tarantooldb` and `tcm`. A hit fails the build.
- Build with `GOPRIVATE` unset and `GOFLAGS=-mod=readonly`, so a private module breaks the build.
- Build the operator and jobs images from public bases only
  (`golang`, `distroless` or `alpine`, `tarantool/tarantool`).

### Tests

- Port the unit tests of every kept package. Delete the tests of removed features.
- Regression test for the pipeline bug: with a `ClusterEnsurer` input the config phase must run.
  A fake client sees the ConfigMap update and the bootstrap Job. It lands with the fix.
- Keep the fake-client e2e contracts.
- Real-cluster e2e on kind or k3s with podman and the public reference image:
  install, Ready, bootstrap (buckets non-zero), a write through the router, teardown.
  It runs as a CI job and as a make target.
- The old matrix harness depends on corp registries and MinIO.
  Port a subset (1x1, 2x2, backup and restore), parameterized by environment variables. Run it manually.

## Delivery order

Each step ends with a green build and a commit.

1. New repo with no corp history. Import the snapshot, rename the module and group,
   apply the pipeline fix and its regression test. This is the first commit.
2. Remove TQE and TCS.
3. Remove the edition layer, centralized delivery, `go-discovery` and TCM.
4. Cancelled. The CE test showed iproto TLS works on CE 3.9.0, so the feature stays.
5. Fold the library subcharts and replace the images with public ones.
6. Add `verify-open`, the e2e target, GitHub Actions CI, the English docs
   and a quickstart based on the podman and k3s demo.

## Risks

- Pruning `pkg/sdk` may expose hidden coupling between packages.
  The `go-arch-lint` rules already in the repo help.
- The reference image needs vshard, crud and the metrics rock. The bootstrap Job must work against it.
  Confirm this early in step 5.
- `box.backup` and election behave as documented on CE 3.x. The e2e covers election and basic writes.
  Backup and restore are covered only by the manual matrix.
- The source code comes from an internal repo. Publishing it as open source needs the owner's approval.
  This is a decision outside the code.

## Known issues in the source that this design addresses or avoids

Found while running tdb-operator on k3s with podman:

- Vendored subchart `.tgz` files are stale (`pdb`, `metrics`, `multicrManifests` missing).
  Addressed by folding the subcharts.
- The pipeline skips publish, bootstrap and post-config on the multi-CR path.
  Addressed by the first-commit fix.
- `charts/tarantooldb/examples/ce.yaml` lists instance names (`demo-router-0-0`) that differ from the
  operator's pod names (`routers-001-0`). Pods crash-loop. The new examples let the operator own the topology.
- The operator does not assume a default StorageClass. The new chart requires the value or documents it clearly.
- The operator renders the TCM cluster id `00000000-0000-0000-0000-000000000000`, which collides with TCM's
  default cluster. Goes away with TCM.

## Known issues carried over

- PVC replace races the replicaset controller on the multi-CR path.
  - The cluster pipeline deletes the pod and the PVC.
  - The TtReplicaset controller does not read the pvc-replace annotation. It may recreate both at once, so the gate may delete the replacement again until the annotation clears.
  - The feature is opt-in through the annotation.
  - Fix idea: make the replicaset controller skip creating pods and PVCs for the named claim while the annotation is set.
  - It needs a matrix test before PVC replace is advertised.

## Facts verified on CE 3.9.0

Checked on 2026-12-02 with the `docker.io/tarantool/tarantool:3.9` image (`Tarantool 3.9.0`, Community build)
run under podman, through `tarantool --config`.

| Claim | Result |
|-------|--------|
| iproto TLS needs Enterprise | False. An instance with `iproto.listen[].params.transport: ssl` started and an `openssl s_client` handshake succeeded (TLSv1.2, peer certificate shown). TLS stays in the operator |
| `config.etcd` needs Enterprise | True. The instance exits with `config.etcd: This configuration parameter is available only in Tarantool Enterprise Edition` |
| `TT_CONFIG_ETCD_*` environment variables need Enterprise | True. The same error is reported for `config.etcd` |
| `replication.failover: election` works | True. The instance started and kept running |
| `box.backup.start` exists | True. `box.backup` is a table with a `start` function |
| `replication.failover: supervised` needs Enterprise | Not confirmed. The config validator accepted it and the instance kept running. A failover coordinator is needed for it to do anything, and none was tested |

Lesson: the plan removed features on documentation claims. Check each such claim against the CE image
before removing code. The etcd and `config.storage` removals are confirmed. The TLS removal was not made.
