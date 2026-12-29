# ADR: Instance Manager (CNPG-aligned)

Status: **accepted** (role/health + local restart shipped)  
Date: 2026-08-15  
Updated: 2026-08-16

## Context

The operator manages Pod/PVC/Service without StatefulSet (CNPG object model). Scale pain remains if the central operator walks O(shards×replicas) on many events. CloudNativePG puts an **Instance Manager (PID 1)** in each Postgres pod for local lifecycle, probes, and **role**; the operator orchestrates.

## Decision

Storage and router pods run under **Instance Manager** (`tarantool-im`) as PID 1 — the normal app pod shape, same idea as CNPG:

1. Supervise Tarantool (`/usr/bin/tarantool`, the path in the official image) with **local restart** on crash (exponential backoff) — avoid Pod recreate for transient exits.
2. HTTP probes for kubelet (`:8083`; readiness requires child alive + dial `POD_IP:3301`).
3. **Role/health:** poll `box.info.ro` via **go-tarantool iproto** (TLS-aware); expose `GET /role` and richer `GET /status` (child pid/restarts/alive). The operator discovers primaries through the discover step and label `vshard-role`.
4. **Discover** probes `box.info.ro` over iproto and patches `vshard-role` labels, at most once per generation.
5. **Not** responsible for: config publish, vshard bootstrap, backup/restore Jobs.

Operator keeps: Pod/PVC/Service/Job ensure, config publish, rebalance/upgrade, per-pod workloads fingerprint compare, **budgeted recreate** (1 delete/pass). Pods are ensured per replicaset by the TtReplicaset controller. Multi-cluster throughput is leader-election + `max-concurrent-reconciles` (CNPG-style; one active manager). Operator replicas are HA only. No operator hard-cap on cluster/shard/RF counts.

## Wiring

Helm passes the operator image as `--instance-manager-image` (binary `/tarantool-im` in that image). Init `install-tarantool-im` copies it into an emptyDir; the tarantool container command is `/im/tarantool-im -- … -- tarantool`. Pods that still lack that init are recreated (`lookupAppPod` reason `instance-manager`). Workloads fingerprint includes `im=<image>`.

## Consequences

- The supervised binary path must be absolute. The default is `/usr/bin/tarantool`, where the official `tarantool` image installs it.
- No separate “bare tarantool” control path in the operator.
- Designated primary (replica index 0) is bootstrap only until IM observes election.
- Further CNPG parity: push more instance-local work into IM; keep central reconcile orchestration-only.
