# ADR: Generic bridges in multi-CR operators

Status: **accepted**  
Date: 2026-08-31

## Context

Multi-CR products (TDB) share one reconcile pipeline:

```text
Product CR ──► adapt.AggregateMultiCR ──► cluster.Handle ──► pipeline.Reconcile
                      ▲
TtCluster / TtReplicaset ──► operators/tt/multicr (group sync, finalizer)
```

Some SDK helpers must read TT platform fields (`TtCluster.spec.config`, `TtReplicaset.spec.instanceConfigs`, config delivery). Importing `operators/tt/api` from every SDK subpackage would:

- pull TT types into generic config/workload code;
- complicate product isolation (product operators must not depend on each other's API);
- create cycles (`config` ↔ `adapt` ↔ `workload`).

`.go-arch-lint.yml` already marks **bridge islands** (`sdk-adapt`, `tt-multicr`, `tt-ctrl`) with `anyProjectDeps: true` and `deepScan: true`.

## Decision

1. **Generic SDK code stays Kind-free.** Functions in `pkg/sdk/config`, `pkg/sdk/workload`, `pkg/sdk/pipeline` operate on `cluster.Handle` and `sdktypes.*` only.

2. **CR → Handle projection lives in bridge packages:**
   - `pkg/sdk/adapt` — shared multi-CR merge (`BuildConfigDesire`, hierarchy merge, mutator, topology from native config).
   - `operators/<product>/adapt` — product CR wiring into `adapt.ConfigDesireInput` / `ProductPlatformInput`.
   - `operators/tt/multicr` — TT group controllers, finalizer, status mirror.

3. **TT-specific types never appear in generic merge helpers.** Example: `adapt/hierarchy.go` accepts `ClusterHierarchyInput` / `ReplicasetHierarchyInput` built from `commonv1.NativeConfig`; TT callers (`multicr_common.go`, `operators/tt/adapt/vanilla.go`) map `TtCluster` / `TtReplicaset` into those structs.

4. **Products import bridges, not each other.** Enforced by archlint component boundaries.

5. **New cross-CR behavior:** add fields to `common/v1alpha1` or opaque `Handle.Product` before adding product Kind imports to SDK.

### Layer sketch

```text
operators/tarantool/adapt     ──► pkg/sdk/adapt ──► pkg/sdk/{config,cluster,types}
operators/tt/{adapt,multicr,ctrl} ──► pkg/sdk/adapt ──► pkg/sdk/pipeline
pkg/sdk/workload                  ──► pkg/sdk/config   (facade re-exports only)
```

## Consequences

- **Positive:** clear place for TT coupling; archlint can allow controlled deps on bridge islands without opening all of `pkg/sdk` to product APIs.
- **Positive:** hierarchy / publish / bootstrap tests run against `config.Reconciler`, not `workload` facade (legacy test path removed).
- **Cost:** two-step API when adding TT-only fields (map in `operators/tt/adapt`, merge in `pkg/sdk/adapt`).
- **Follow-up:** incremental `operators/*/internal/` move for product-only controllers; optional split of `pkg/sdk/adapt` if it grows beyond ~15 bridge files.

## References

- [`pkg/sdk/ARCHITECTURE.md`](../pkg/sdk/ARCHITECTURE.md) — feature table & extension points
- `docs/ROADMAP_SDK.md` — P2 checklist
- `.go-arch-lint.yml` — `sdk-adapt`, `tt-multicr`, `tt-ctrl` components
