# Hosting SFM

The production stack runs on one Docker host. It includes a Caddy proxy, PostgreSQL, Tika, the
SFM server and a worker. Use the bundled Qdrant or connect your own. AI models can run on the
same host, on another machine, or at a provider you choose.

Follow the [installation guide](install.md), choose a [network mode](network.md), create the
first administrator, and take a [backup](backup-restore.md).

| Guide | Contents |
|---|---|
| [install.md](install.md) | Install, configure, and start SFM |
| [network.md](network.md) | Private HTTP, an existing certificate, or automatic TLS |
| [configuration.md](configuration.md) | Environment settings and defaults |
| [vector-database.md](vector-database.md) | Bundled and external Qdrant |
| [operations.md](operations.md) | Health, logs, metrics, and file imports |
| [backup-restore.md](backup-restore.md) | Schedule backups and practice restoring |
| [upgrade.md](upgrade.md) | Upgrade, reindex, and roll back |
| [ai-recipes.md](ai-recipes.md) | Local, cloud, hybrid, and no-AI setups |
| [privacy.md](privacy.md) | Data sent to providers and ways to keep it local |
| [sizing.md](sizing.md) | Disk, memory, and model hardware |
| [troubleshooting.md](troubleshooting.md) | Diagnose common errors and warnings |
| [security-checklist.md](security-checklist.md) | Review the production installation |
