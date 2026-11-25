# Troubleshooting

Commands below use `prod.sh` as shorthand for `/opt/sfm/infra/scripts/prod.sh`. Run it with
the permissions you used during [installation](install.md).

## Compose says `required variable SFM_VERSION is missing a value`

Set `SFM_VERSION` in the production `.env` to the exact release you checked out, without the
leading `v`. If it is already set, check that Compose is reading the production `.env` and no
shell variable overrides its value. Run `prod.sh check` again.

## `prod.sh check` prints `ERROR` or preflight refuses to start

Run `prod.sh check` if Compose reports `service "preflight" didn't complete successfully: exit 1`.
Each `ERROR` line names the variable, the problem and the fix. Correct all errors, run the check
again, then run `prod.sh up`. See [Configuration](configuration.md).

## Compose says `bind source path does not exist`

With `tls-provided`, check that `SFM_TLS_CERT_FILE` and `SFM_TLS_KEY_FILE` are absolute paths to
files on the Docker host. Restore missing files or correct the paths, then run `prod.sh up`.

## Compose says `port is already allocated`

Another process is listening on a requested port. Check `prod.sh ps` and the host's listeners.
Set free ports in `.env`. If a proxy already owns ports 80 and 443, follow
[Behind another reverse proxy](network.md#behind-another-reverse-proxy).

## Compose says `Pool overlaps with other one on this address space`

Another network, such as the `edge` network of a different SFM project, uses the subnet selected
for this stack. Inspect the host's networks with `docker network ls` and `docker network inspect`.
Set `SFM_EDGE_SUBNET` to a free subnet, then recreate this stack with `prod.sh down` followed by
`prod.sh up`. Keep the volumes when bringing the stack down.

## `tls-auto` has no certificate

Inspect `prod.sh logs proxy-tls-auto`. Confirm that public DNS records for `SFM_DOMAIN` point to
this host over IPv4 and, when present, IPv6. Make sure ports 80 and 443 are reachable through the
firewall and any port forwarding. If the ACME authority reports a rate limit, follow its retry
instructions. Use its staging directory when rehearsing issuance. See
[Mode tls-auto](network.md#mode-tls-auto).

## A device does not trust the `tls-provided` certificate

Check that the URL's hostname matches the certificate, the certificate has not expired and the
proxy serves the full chain. Install the trust root of a private CA in the device's system trust
store. After replacing or renewing files, follow [Mode tls-provided](network.md#mode-tls-provided)
to recreate the proxy.

## The app says the server is unavailable or the proxy returns 502

Verify the scheme, host and port from the device. Request `/healthz` through the proxy. A 502
usually means the proxy cannot reach its upstream. Check `prod.sh ps` and `prod.sh logs server`
for a stopped or unhealthy server, and verify that you are running the expected proxy profile.

## `/readyz` returns 503 `not_ready`

The server cannot reach PostgreSQL. Check `prod.sh ps`, `prod.sh logs postgres` and
`prod.sh logs server`. Verify PostgreSQL has disk space and the database settings are correct. If
the stack just started, give its startup and migrations time to finish, then check readiness again.

## Uploads stall behind an existing proxy

Disable request and response buffering on the outer proxy. Allow bodies up to
`SFM_MAX_UPLOAD_BYTES` and use an idle timeout longer than a minute. Preserve `Host` and forward
`X-Forwarded-Proto` and `X-Forwarded-For`. See
[Behind another reverse proxy](network.md#behind-another-reverse-proxy).

## Search shows a degraded-mode warning

| Warning | What it means | What to check |
|---|---|---|
| `embed_unavailable` | Search matches terms, with reranking when available. | Verify the `embed` assignment and connection in **Administration › AI**. |
| `rerank_unavailable` | Results use the order from rank fusion. | Verify the `rerank` assignment and connection in **Administration › AI**. |
| `reindexing` | Without the old embedding model, search uses terms while the index rebuilds. | Track the rebuild under **Administration › Index**. |
| `dense_incomplete` | Semantic search covers only chunks with dense vectors. The warning shows coverage. | Check indexing jobs and embedding availability after a large import or outage. |

`SFM_SEARCH_STRICT=true` makes degraded search return 503 instead of results with a warning.

## Search is empty after a restore

Open **Administration › Index** and check whether rebuilding is in progress. It can briefly
show `collections_missing`. If nothing is running, review the restore output and check the
worker and AI connections. Start the rebuild from the index screen to see the estimate before
confirming. See [Vector index after restore](backup-restore.md#the-vector-index-after-a-restore).

## Files are waiting for a model

Check the role shown in the job queue. Assign a model that passes its capability test, restore
the connection, or review its daily budget if background work paused. Pending jobs resume when
the role is available. See [AI recipes](ai-recipes.md).

## A container keeps restarting

Find the container ID with `prod.sh ps -q SERVICE`, then check whether it was killed for using
too much memory.

```sh
sudo docker inspect -f '{{.State.OOMKilled}}' CONTAINER_ID
```

If `OOMKilled` is `true`, check available host memory and the service's
[memory limit](sizing.md#memory-limits). After changing its `SFM_MEM_*` value in `.env`, run
`prod.sh up`. For other startup failures, inspect `prod.sh logs SERVICE`.

## `restore.sh` refuses a backup or target

| Message | What to do |
|---|---|
| `is not empty` | Restore to an empty project, or follow the instructions for `--replace` if you intend to overwrite this project's data. |
| `made with another SFM_SECRET_KEY` | Set the original master key in the target `.env` and run `prod.sh check` before retrying. |
| `Restoring into an older release is not supported` | Set `SFM_VERSION` to the backup's release or a newer one and use the corresponding checkout. |
| `does not match SHA256SUMS` | Verify the original copy and transfer it again, or use a different verified backup. Keep the original checksums. |

See [Backup and restore](backup-restore.md) for the restore procedure.

## `backup.sh` fails

Check free space on the backup filesystem and confirm that the backup process can write to the
destination. Choose another mount with `backup.sh --dest DIR` if needed. For `pg_dump failed`,
inspect `prod.sh logs postgres` and the space and permissions of the destination. If the script
reports that services did not restart, check `prod.sh ps` and run `prod.sh up`.

## `SFM_SECRET_KEY` is lost

Look for the original key in a password manager or the separately stored `.env`. A replacement
key cannot decrypt the stored AI credentials. Restoring a backup requires the original key. Keep
any running installation and its volumes intact while you look for the key. See
[Keys and secrets](privacy.md#keys-and-secrets).
