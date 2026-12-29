# External replication

Peers and topology belong in **Tarantool config** (`spec.config` / Helm `config:` overlay). The operator merges tier-2 `config.groups.external` (or per-shard instances) into published `config.yml`.

```yaml
config:
  groups:
    external:
      replicasets:
        replicaset-external-0:
          instances:
            peer-0:
              iproto:
                advertise:
                  client: admin@remote-host:3301
                listen:
                  - uri: remote-host:3301
    # peerInShard: add instances under storages.replicasets.replicaset-storage-N
```

Optional **CR** field `spec.externalReplication` (not Helm values) drives operator Jobs for non-declareOnly strategies:

```yaml
spec:
  externalReplication:
    enabled: true
    mode: async                 # async|sync
    strategy: declareOnly       # declareOnly|peerInShard|sideGroup|applyJob
    endpoints:
      - "admin@remote-host:3301"
    # peerInShard:
    # shards:
    #   - shard: 0
    #     endpoints:
    #       - name: ext-storage-0-2
    #         uri: admin@bare-metal:3301
```

## Strategies

| strategy | Behavior |
|----------|----------|
| `declareOnly` (default) | Spec/Status only; configure peers manually. `externalReplicationReady` when endpoints/shards present. |
| `peerInShard` | Extra instances in `replicaset-storage-N` in `config.yml` → publish → Job TCP probe. Ready after Job Succeeded. |
| `sideGroup` | Separate `groups.external` in config → publish → Job probe. |
| `applyJob` | In-cluster topology unchanged; Job probes endpoints. Ready after Job Succeeded. |

Passwords: do not put secrets in Spec plaintext beyond URI login; use existing admin/client SecretRefs. Operator does not install Tarantool on remote hosts.

## Runbook

1. Network path / Security Groups allow iproto to remotes.
2. Replication user on both sides.
3. Set peers in `config.groups` (Helm `config:`) or patch `spec.externalReplication` for operator Job strategies.
4. Wait for `status.externalReplicationReady` (Job label `job=ext-replication` for non-declareOnly).
5. Monitor the lag with `box.info.replication` on the replicating instances.

Disable: `enabled: false` and remove remote peers from Tarantool config if they were published.
