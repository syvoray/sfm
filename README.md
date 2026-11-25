# Syvoray File Master (SFM)

Self-hosted file manager that understands your files with the AI you choose: local models or your own provider keys.

Status: early development. Not ready for production use.

## Self-hosting

Use the [hosting guide](docs/hosting/README.md) to configure TLS, run SFM, and prepare backups.

## Quick start

Requires Docker with Compose v2 or later.

```sh
make dev-up
curl http://localhost:8080/v1/server-info
make dev-down
```

On first use, `make dev-up` creates `infra/compose/.env` from the example with a random database
password and a random secret key (`SFM_SECRET_KEY`, which signs tokens: changing it signs every user
out). PostgreSQL keeps the password it was first started with: to change it later, run
`docker compose -f infra/compose/docker-compose.yml --env-file infra/compose/.env down -v` (this
deletes the development database, every uploaded file and the search index: `-v` removes the
`pgdata`, `data` and `qdrant` volumes), edit `.env`, and run `make dev-up` again.

The server starts without users. The first admin comes from `POST /v1/setup`, which the app calls
on its first connection, or from the command line, which asks for the password without showing it
(or reads it as the first line of standard input):

```sh
docker compose -f infra/compose/docker-compose.yml --env-file infra/compose/.env \
  exec server sfm admin user create --email you@example.com --name You --role admin
```

## Background jobs and importing an existing collection

`make dev-up` starts with AI unconfigured: files wait for it, and an administrator connects a provider
or a local runtime under `/v1/admin/ai` (see [`docs/ai/bootstrap.md`](docs/ai/bootstrap.md) for doing it
from a file). `make dev-up-fakeai` binds every AI role to a deterministic fake instead, for working on
SFM itself; never use it with real files.

`make dev-up` starts a `worker` next to the server. It detects the real type of every new file,
reads its technical metadata (EXIF, duration, pages) and makes its thumbnails, purges the trash
after `SFM_TRASH_RETENTION` and keeps the newest `SFM_VERSION_KEEP` versions of each file. For a
single process, run `sfm serve --with-worker` instead. The worker serves `/metrics` and `/healthz`
on `127.0.0.1:${SFM_WORKER_METRICS_PORT}` (9091 by default).

To bring in files you already have, put the folder under `infra/compose/import/` (or point
`SFM_IMPORT_DIR` in `infra/compose/.env` at the folder that holds it) and run:

    docker compose -f infra/compose/docker-compose.yml --env-file infra/compose/.env \
      exec server sfm admin import /import/<folder> --user you@example.com --into /Imported

Names, folders and modification times are kept. The source is mounted read-only and never
changed; the server and the worker run as uid 10001, so the folder and its files must be readable
by that user (`chmod -R a+rX` on the folder does it). Running the same command again brings in only what is new or changed, so an interrupted
import can simply be started again. Imported files are processed after the files people upload.
Before copying, the command prints how many files and bytes it would import, by media kind; add
`--dry-run` to stop there without importing anything.

## Local AI models

SFM talks to any OpenAI-compatible endpoint. To run the models on your own GPUs (vLLM or llama.cpp on NVIDIA, AMD or Intel), or with Ollama or LM Studio on a single machine, see [infra/models](infra/models/README.md).

## Search

Search finds files by meaning and by name: every query is embedded and reranked by the AI roles you
bind, and answers with a notice instead of failing when one of them is down. These variables tune it:

| Variable | Default | Meaning |
|---|---|---|
| `SFM_QDRANT_URL` | `qdrant:6334` | gRPC address of Qdrant: `host:port`, `http://host:port` or `https://host:port`. |
| `SFM_QDRANT_TLS` | `false` | Talk TLS to Qdrant (also on with an `https://` URL). |
| `SFM_QDRANT_API_KEY` | (none) | API key of Qdrant; never logged. In the development stack, set it in `infra/compose/.env`: the bundled Qdrant then requires it, and the server and the worker send it. |
| `SFM_QDRANT_PREFIX` | `sfm` | Prefix of the collections and aliases, to share one Qdrant between installations. |
| `SFM_SEARCH_STRICT` | `false` | Answer 503 instead of a degraded result when embedding or reranking is unavailable. |
| `SFM_SEARCH_RERANK_CANDIDATES` | `64` | Candidates the reranker reorders (at most what the bound reranker accepts). |
| `SFM_EMBED_DIMENSIONS` | `0` | Reduce the vectors of a Matryoshka embedding model to this size (32 to 8192); 0 keeps the model's. |

### Search index

The search index lives in Qdrant and is always rebuilt from Postgres, so backups only need Postgres.
After restoring a backup, run `sfm admin reindex` (no arguments, no prompt): a worker rebuilds the index
within seconds, and search works again while it fills. `GET /v1/admin/index` shows the progress and what
a full re-embedding would cost.

## Repository layout

| Path | Contents |
|---|---|
| `api/` | The OpenAPI contract, the single source of truth for the server and the apps. |
| `server/` | The `sfm` server: API, worker and command line, in Go. |
| `apps/` | The Flutter apps for Android, iOS, macOS, Windows and Linux. |
| `infra/` | Docker Compose stacks, local AI recipes and operational scripts. |
| `docs/` | Design spec, implementation plans and documentation. |

## License

Licensed under the Apache License, Version 2.0. See [LICENSE](LICENSE).
