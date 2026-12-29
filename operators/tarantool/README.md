# operators/tarantool

TarantoolDB product operator: multi-CR sync, backup/restore, platform pipeline wiring.

## Public entry points

| Package | Role |
| --- | --- |
| [`api/v1alpha1/`](api/v1alpha1/) | CRD types (Kubebuilder) |
| [`adapt/`](adapt/) | `AggregateMultiCR` — product graph → `cluster.Handle` |
| [`controller/`](controller/) | Reconcilers + `SetupWithManager`; thin wrappers for TT wiring |
| [`webhook/`](webhook/) | Admission webhooks |
| [`hooks/`](hooks/) | `ProductHooks` / augmenters |
| [`addons/`](addons/) | Pipeline step 5 (spaces, extrepl) |

## Internal (product-only)

| Package | Role |
| --- | --- |
| [`internal/wiring/`](internal/wiring/) | TtCluster / TtReplicaset platform wiring |
| [`internal/sync/`](internal/sync/) | Multi-CR labels + config→group topology sync |
| [`internal/ops/`](internal/ops/) | Shared backup/restore controller helpers |

`cmd/` and `internal/operator/manager` import only public packages above — not `internal/*`.

## Flow

```text
TarantoolCluster → controller (sync) → TtCluster → tt/controller + pipeline
TarantoolStorage/Routers → tt/multicr → TtReplicaset
```

See [`pkg/sdk/ARCHITECTURE.md`](../../pkg/sdk/ARCHITECTURE.md) for SDK layers.
