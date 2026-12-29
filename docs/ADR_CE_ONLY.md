# ADR: CE-only operator

Status: accepted

## Decision

- The operator targets Tarantool Community Edition only.
- File config delivery is the only delivery mode.
- `cmd/manager` is the only binary. It has no edition flag.
- iproto TLS stays. A test on Tarantool CE 3.9.0 showed that it works.

## Removed

- Centralized config delivery (etcd and Tarantool storage). It needs Tarantool Enterprise Edition.
- Config drift watch, config integrity signing and etcd discovery. They depend on centralized storage.
- Config delivery pod environment for etcd and `config.storage` (`TT_CONFIG_ETCD_*`, `TT_CONFIG_STORAGE_*`).
- The Tarantool Cluster Manager. It needs closed binaries.

## Failover

- `election` is the supported failover mode and works on CE.
- The renderer can still emit `replication.failover: supervised`. Tarantool CE 3.9.0 accepted it in a quick test, but it needs a failover coordinator and nothing here tests it. Treat it as unsupported.

## Validation

- Webhooks reject `spec.configDelivery.type` other than empty or `file`.
- Webhooks require `spec.configStorage.file` on `TarantoolCluster`.
- The rules live in `pkg/sdk/config/validate_ce.go`.
- The fields `configStorage.etcd`, `.tarantool` and `.integrity` no longer exist in the API. The API server prunes them and the webhook cannot see them.
- kubectl 1.27 and later reject unknown fields by default (`--validate=strict`). Older clients and `--validate=false` drop them silently.
- A `TarantoolCluster` stored with `configStorage.etcd` reads back as `configStorage: {}` after pruning. The webhook then rejects every update to it, including removing the finalizer. Before upgrading, edit such an object to `configStorage: {file: {}}` or delete it.

## No upgrade path from tarantool-operator

- This operator is a new project. It does not migrate clusters created by tarantool-operator.
- The topology fingerprint format changed when the etcd workloads were removed.
- A cluster created by an older build re-runs bootstrap (idempotent) and one vshard rebalance on its first reconcile.
- Leftover `*-etcd-N` pods, their PVCs and the `-etcd-headless` Service are not managed or deleted. Remove them by hand.

See `docs/plans/2026-10-02-tarantool-ce-operator-design.md`.
