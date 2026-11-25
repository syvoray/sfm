# Upgrade

## Before you start

Read the new release's notes in `docs/releases/X.Y.Z.md`, especially the
`Reindex required` field. You can skip releases. The server applies migrations in order.
Going back after a migration requires a restore.

## Upgrade

```sh
sudo git -C /opt/sfm fetch --tags
sudo git -C /opt/sfm checkout vX.Y.Z
sudo /opt/sfm/infra/scripts/upgrade.sh X.Y.Z
```

The script downloads the images first. A failed download leaves the running stack and
`.env` alone. It takes a backup with the server and worker temporarily stopped, writes the
new `SFM_VERSION`, and starts the stack. On startup the server applies pending migrations.
The script checks health and the version reported by the server.

Use `--backup-dest DIR` to choose a destination. If you already have a verified backup of
the current data, `--skip-backup` skips this step.

## When a reindex is needed

Reindex if the release notes say `Reindex required: yes`, if you change the embedding
model, after a restore, or if you switch Qdrant instances. Administration › Index shows
the time and cost estimate before asking you to confirm. To request a rebuild directly:

```sh
sudo /opt/sfm/infra/scripts/prod.sh exec server sfm admin reindex
```

## How long a reindex takes

When only the schema or tokenizer changes, SFM can reuse compatible dense vectors from
the active index without calling the embedding provider. Otherwise, estimate the time
from the number of chunks divided by the model's throughput. For example, 3 million
chunks at 200 chunks per second take about 4 hours 10 minutes. Check the index screen
after the first few minutes for the measured rate.

Search uses the old index until the switch to the rebuilt index. If the old embedding
model is unavailable, search falls back to term matching with the `reindexing` warning.
The final switch is atomic.

## Rollback

If the upgrade reports that no migration ran, set `SFM_VERSION` back in `.env` and run
`prod.sh up`. Use the old checkout too if Compose or the scripts changed between releases.

If a migration ran or its status is unknown, return to the old tag and image version,
then run `restore.sh --replace` with the backup path in the upgrade error. Restoring
replaces all changes made since the backup. The older server requires its own schema.

```sh
sudo git -C /opt/sfm checkout vOLD_VERSION
sudoedit /opt/sfm/infra/compose/prod/.env
sudo /opt/sfm/infra/scripts/restore.sh --replace /var/backups/sfm/sfm-backup-YYYYmmddTHHMMSSZ
```

## PostgreSQL major versions

The stack uses `postgres:18`. A future major-version upgrade will include release
instructions for a logical dump on the old stack and a restore on the new one.
