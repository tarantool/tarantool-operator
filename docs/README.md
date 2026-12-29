# Documentation

| Read | When |
|---|---|
| [QUICKSTART.md](QUICKSTART.md) | You want a cluster running on k3s or kind |
| [OPERATOR.md](OPERATOR.md) | You operate clusters: scale, upgrade, pause, retention, metrics |
| [TROUBLESHOOTING.md](TROUBLESHOOTING.md) | Something failed: reasons, symptoms, fixes |
| [BACKUP_RESTORE.md](BACKUP_RESTORE.md) | Backups and restores to S3 |
| [EXTERNAL_REPLICATION.md](EXTERNAL_REPLICATION.md) | Replicating from or to another Tarantool cluster |
| [ARCHITECTURE.md](ARCHITECTURE.md) | How the operator is built: pipeline, packages, CRDs |
| [../charts/README.md](../charts/README.md) | Helm chart values |
| [../QUALITY.md](../QUALITY.md) | Running the checks and the end-to-end test |

## Decisions

- [ADR_CE_ONLY.md](ADR_CE_ONLY.md): why the operator targets Tarantool Community Edition only
- [ADR_OPERATOR_SDK.md](ADR_OPERATOR_SDK.md): platform engine and product layer
- [ADR_GENERIC_BRIDGES.md](ADR_GENERIC_BRIDGES.md): kind-free adapters between them
- [ADR_INSTANCE_MANAGER.md](ADR_INSTANCE_MANAGER.md): the instance manager in each pod
