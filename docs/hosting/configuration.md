# Configuration reference

The production Compose stack reads `infra/compose/prod/.env`. Use one assignment per line.
Exported shell variables take precedence over the file when Compose interpolates it.
After editing it, run `prod.sh up` to check the settings and apply them. Keep the file
outside Git with mode 600. There is no setting for the
[first administrator](install.md#create-the-first-administrator).

| Variable | Default | Meaning |
|---|---|---|
| `SFM_VERSION` | Required | Exact release number without the leading `v` |
| `SFM_POSTGRES_PASSWORD` | Required | Database password, 16+ letters, digits, hyphens, or underscores |
| `SFM_SECRET_KEY` | Required | 32 random bytes in standard base64 |
| `COMPOSE_PROFILES` | `tls-auto,qdrant` in the template | One network mode, optionally with bundled Qdrant |
| `SFM_BIND_ADDR` | `127.0.0.1` in the template | Host address for the proxy's published ports. Set it explicitly for remote access |
| `SFM_HTTP_PORT` | `80` | Host HTTP port |
| `SFM_HTTPS_PORT` | `443` | Host HTTPS port |
| `SFM_DOMAIN` | Empty | Name used by clients in either TLS mode |
| `SFM_TLS_CERT_FILE` | Empty | Absolute path to the PEM certificate chain for `tls-provided` |
| `SFM_TLS_KEY_FILE` | Empty | Absolute path to the unencrypted PEM key for `tls-provided` |
| `SFM_ACME_EMAIL` | Empty | Account contact address for `tls-auto` |
| `SFM_ACME_CA` | Let's Encrypt | ACME directory URL |
| `SFM_PROXY_TRUSTED_PROXIES` | Empty | Upstream proxy addresses or CIDRs, separated by spaces |
| `SFM_EDGE_SUBNET` | `172.31.255.0/24` | Docker subnet for proxy-to-server traffic |
| `SFM_QDRANT_URL` | Empty | External Qdrant gRPC `host:port`; leave empty with bundled Qdrant |
| `SFM_QDRANT_API_KEY` | Empty | API key for external Qdrant |
| `SFM_QDRANT_TLS` | `false` | Use TLS for external Qdrant gRPC |
| `SFM_QDRANT_PREFIX` | `sfm` | Unique collection and alias prefix |
| `SFM_AI_EXTERNAL` | `allow` | Set to `deny` to restrict AI connections to local destinations |
| `SFM_AI_LOCAL_HOSTS` | Empty | Additional hosts treated as local AI destinations |
| `SFM_AI_BOOTSTRAP_FILE` | Empty | Optional bootstrap file path in the container |
| `SFM_SEARCH_STRICT` | `false` | Return 503 when search would be degraded |
| `SFM_METRICS_PORT` | `9090` | Server metrics port on host loopback |
| `SFM_WORKER_METRICS_PORT` | `9091` | Worker metrics port on host loopback |
| `SFM_MEM_SERVER` | `1g` | Server memory limit |
| `SFM_MEM_WORKER` | `4g` | Worker memory limit |
| `SFM_MEM_POSTGRES` | `2g` | PostgreSQL memory limit |
| `SFM_MEM_QDRANT` | `4g` | Bundled Qdrant memory limit |
| `SFM_MEM_TIKA` | `2g` | Tika memory limit |
| `SFM_BACKUP_DIR` | `/var/backups/sfm` | Backup destination when no `--dest` is given |
| `SFM_IMPORT_DIR` | `./import` | Directory next to Compose, or a custom path mounted at `/import` |
| `SFM_IMAGE` | `ghcr.io/syvoray/sfm-server` | Image repository, without a tag |
| `SFM_LOG_LEVEL` | `info` | Server and worker log verbosity |
| `SFM_DB_CONNECT_TIMEOUT` | `30s` | Time allowed to connect to PostgreSQL on startup |
| `SFM_AUTO_MIGRATE` | `true` | Apply pending migrations when the server starts |
| `SFM_SHUTDOWN_TIMEOUT` | `15s` | Maximum time for graceful shutdown |
| `SFM_MAX_UPLOAD_BYTES` | `53687091200` | Maximum upload size in bytes |
| `SFM_ACCESS_TOKEN_TTL` | `15m` | Access token lifetime |
| `SFM_REFRESH_TOKEN_TTL` | `1440h` | Refresh token lifetime |
| `SFM_CONTENT_URL_TTL` | `6h` | Signed content URL lifetime |
| `SFM_UPLOAD_TTL` | `168h` | Lifetime of unfinished uploads |
| `SFM_TRASH_RETENTION` | `720h` | Time before trash becomes eligible for purge |
| `SFM_VERSION_KEEP` | `10` | File versions to keep |
| `SFM_PROBE_CONCURRENCY` | `2` | Concurrent file probes per worker |
| `SFM_TOOL_TIMEOUT` | `2m` | Time limit for a local probe tool |
| `SFM_TOOL_MEMORY_MB` | `2048` | Probe process memory limit in MB, or `0` for unlimited |
| `SFM_AI_HEALTH_INTERVAL` | `15s` | Interval between AI health checks |
| `SFM_VISION_MAX_PDF_PAGES` | `50` | Maximum PDF pages eligible for vision analysis |
| `SFM_MEDIA_MAX_ANALYZED` | `4h` | Maximum duration analyzed for one audio or video file |
| `SFM_NOTE_MAX_DURATION` | `10m` | Maximum duration of a voice note |
| `SFM_SEARCH_RERANK_CANDIDATES` | `64` | Maximum search candidates sent to the reranker |
| `SFM_EMBED_DIMENSIONS` | `0` | Use the model's native dimension, or set a smaller supported dimension |

## Set by the stack

| Variable | Value |
|---|---|
| `SFM_HTTP_ADDR` | `:8080` |
| `SFM_METRICS_ADDR` | `:9090` |
| `SFM_DATABASE_URL` | Internal PostgreSQL URL generated from the database password |
| `SFM_DATA_DIR` | `/var/lib/sfm` |
| `SFM_TRUSTED_PROXIES` | `SFM_EDGE_SUBNET`, the Docker range trusted for forwarded client IPs |
| `SFM_TIKA_URL` | `http://tika:9998` |
| `SFM_LOG_FORMAT` | `json` |
