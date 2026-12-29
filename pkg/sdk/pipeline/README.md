# pkg/sdk/pipeline

Shared reconcile orchestrator for all products. Products build [`cluster.Handle`](../cluster/handle.go) and call [`Reconcile`](pipeline.go).

## Phases

| # | Phase | File | What happens |
| --- | --- | --- | --- |
| 1 | Restore early | [`pipeline_steps.go`](pipeline_steps.go) | Scaffold + member restore Jobs; blocks while running |
| 2 | Workloads | [`pipeline_steps.go`](pipeline_steps.go) | Recovery gates → [`workload.ReconcileAll`](../workload/reconcile.go) |
| 3 | Config + post | [`config.go`](config.go), [`pipeline_steps.go`](pipeline_steps.go) | Publish → restore-creds → bootstrap |
| 4 | Post-config | [`post.go`](post.go) | Config restart → upgrade → rebalance → discover → backup |
| 5 | Addons | [`pipeline_steps.go`](pipeline_steps.go) | Product `Addons.ReconcileAddons` (gRPC, scheduler, …) |

Entry point: [`Reconcile`](pipeline.go) — see godoc for full order.

## Options

[`types.PipelineOptions`](../types/types.go) wires dependencies:

| Field | Required | Role |
| --- | --- | --- |
| `Client`, `Scheme` | Client yes | K8s API |
| `Hooks` | yes (or on Handle) | Roles, bootstrap, fingerprint |
| `Sink` | yes | Status / conditions |
| `Workloads` | recommended | Must implement `workload.Ensurer` (usually `*workload.Reconciler`) |
| `Addons` | optional | Product step 5 |
| `DisableUpgrade`, `DisableRebalance` | optional | Skip post-config Jobs in tests |

## Usage (product controller)

```go
h, err := adapt.AggregateMultiCR(ctx, c, input)
wr := &workload.Reconciler{Client: c, Scheme: scheme}
return pipeline.Reconciler{Options: sdktypes.PipelineOptions{
    Client: c, Scheme: scheme, Hooks: h.Hooks, Labels: h.Labels,
    Sink: sink, Workloads: wr, JobsImage: jobsImage, Addons: addons,
}}.Reconcile(ctx, h)
```

## Tests

- Unit: [`pipeline_test.go`](pipeline_test.go) — phase helpers, gates, error paths
- Integration: [`pipeline_integration_test.go`](pipeline_integration_test.go) — minimal Handle through workloads + config

## Related

- [`../ARCHITECTURE.md`](../ARCHITECTURE.md) — decision tree + feature table
- [`../workload/README.md`](../workload/README.md) — phase 2 materialization
- [`../config/README.md`](../config/README.md) — phase 3 config publish
