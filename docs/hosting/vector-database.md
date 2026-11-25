# Vector database

The `qdrant` profile runs Qdrant on an internal network with no published ports, no API key,
and telemetry disabled. Its index lives in the `qdrant` volume. Set the memory limit with
`SFM_MEM_QDRANT`.

## Use your own Qdrant

Use the version in the [production Compose file](../../infra/compose/prod/docker-compose.yml)
or a newer version of the same major release. Remove `qdrant` from `COMPOSE_PROFILES`, then set:

| Setting | Value |
|---|---|
| `SFM_QDRANT_URL` | gRPC host and port, for example `192.0.2.10:6334` |
| `SFM_QDRANT_API_KEY` | The API key of that Qdrant instance |
| `SFM_QDRANT_PREFIX` | A prefix unique to this SFM installation |
| `SFM_QDRANT_TLS` | `true` when the gRPC endpoint uses TLS |

Use a private network or VPN for the external connection. For Qdrant on the Docker host,
use `host.docker.internal:6334` and bind Qdrant to an interface the containers can reach.
Each SFM collection and alias starts with the prefix. Two installations must use different
prefixes when they share an instance.

## Not in backups

Backups contain the data needed to rebuild the index. Reindex after restoring or changing
between bundled and external Qdrant. See [backup and restore](backup-restore.md).
