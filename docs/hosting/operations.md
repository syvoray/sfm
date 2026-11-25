# Operating SFM

## Health

`/healthz` returns 200 while the server process is live. `/readyz` returns
`{"status":"ready"}`, or 503 with `not_ready` if the database is unavailable.
`prod.sh ps` shows container health. The worker's `sfm healthcheck --metrics` checks
`/healthz` on the metrics listener at `127.0.0.1:9091` on the host. It returns 503 if the
last queue heartbeat is over a minute old.

## Logs

The server and worker emit JSON logs. Match the `X-Request-Id` response header to the
`request_id` field in the log. Each long-running container rotates up to five 10 MB files.

```sh
sudo /opt/sfm/infra/scripts/prod.sh logs -f --tail 100 server
sudo /opt/sfm/infra/scripts/prod.sh logs server | grep '"request_id":"<id>"'
```

## Metrics

Prometheus can scrape both endpoints from the host.

```yaml
scrape_configs:
  - job_name: sfm
    static_configs:
      - targets: ["127.0.0.1:9090", "127.0.0.1:9091"]
```

The server exposes `sfm_build_info`, `sfm_http_requests_total`, and
`sfm_http_request_duration_seconds`. List the module's metric descriptions with:

```sh
curl -fsS http://127.0.0.1:9090/metrics | grep '^# HELP sfm_'
```

## Admin screens

In the app's Administration area, check AI health, usage and budget, the job queue, and
index status.

## Import existing files

Put the source under `SFM_IMPORT_DIR` (by default `/opt/sfm/infra/compose/prod/import`).
Make the source readable by container UID 10001. The stack mounts it read-only and processes
imports after uploads. Rerunning the command takes only new or changed files.

```sh
sudo /opt/sfm/infra/scripts/prod.sh exec -T server \
  sfm admin import /import/photos --user you@example.org --into /Imported
```

## Restarts and limits

Long-running services use `restart: unless-stopped`. Set each memory limit with its
`SFM_MEM_*` setting. When a container restarts repeatedly, check `OOMKilled` using
`docker inspect -f '{{.State.OOMKilled}}' <container>`. The server and worker have 30
seconds to stop gracefully. PostgreSQL has one minute.
