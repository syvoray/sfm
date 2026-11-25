# Backup and restore

## What a backup contains

| File | Contents |
|---|---|
| `db.dump` | PostgreSQL custom-format dump of the SFM database |
| `data.tar` | Archive of the SFM data volume |
| `manifest` | Format, source version, key fingerprint, and file sizes |
| `SHA256SUMS` | Checksums for all three files above |

Keep `.env` and `SFM_SECRET_KEY` separately. Restore requires the original key for
encrypted AI credentials. The vector index is rebuilt from the backup. Back up the proxy
certificates separately if you need them.

## Take a backup

```sh
sudo /opt/sfm/infra/scripts/backup.sh --dest /var/backups/sfm --keep 14
```

The server and worker stop while the dump and data archive are written. During that time
the apps cannot reach SFM. Allow enough time and free space for a copy of the data volume.

The scripts coordinate backup, restore, and the version switch with a lock directory
beside `.env`. If a killed process leaves the lock behind, confirm that the operation
has ended before removing the empty lock directory reported by the script.

## Schedule it

To back up daily at 03:30, add this line to `/etc/cron.d/sfm-backup`.

```cron
30 3 * * * root /opt/sfm/infra/scripts/backup.sh --keep 14 >>/var/log/sfm-backup.log 2>&1
```

## Keep copies elsewhere

Backups include all the files and the password hashes. Copy them to another host or store
them off-site with encryption. Verify a copy after transferring it.

```sh
cd /var/backups/sfm/sfm-backup-YYYYmmddTHHMMSSZ
sha256sum -c SHA256SUMS
```

## Restore on a new host

Follow [installation through configuration](install.md#configure) and leave the stack
stopped. Use the original `SFM_SECRET_KEY` and a release at least as new as the backup.
Use a copy kept outside any scheduled backup retention directory.

```sh
sudo /opt/sfm/infra/scripts/restore.sh /var/backups/sfm/sfm-backup-YYYYmmddTHHMMSSZ
```

## Restore over an existing installation

Add `--replace` to replace the database, file volume, and bundled Qdrant index for this
project. Type the project name at the prompt. The proxy's certificate and configuration
volumes stay in place. Add `--yes` only for automation that already verified the target.

## The vector index after a restore

After the stack is healthy, restore requests `sfm admin reindex`. The worker picks it up
within 10 seconds. Administration › Index may report `collections_missing` at first.
The worker also rebuilds automatically if the collections are gone. Search fills in as
the rebuild progresses.

An external embedding provider receives the chunks again and may charge for them.
`--no-reindex` is useful with an external Qdrant whose collections still exist.
Start a rebuild later from Administration › Index to see the estimate before committing.
See [how long a reindex takes](upgrade.md#how-long-a-reindex-takes).

## Test your backups

Prepare `/root/drill.env` with the same master key and distinct loopback HTTP and metrics
ports. Use another free subnet for `SFM_EDGE_SUBNET`, such as `172.31.254.0/24`, and choose
bundled Qdrant or a distinct external prefix. Restore into the separate project and test
that you can log in and retrieve your files.

```sh
sudo env SFM_PROJECT=sfm-drill SFM_ENV_FILE=/root/drill.env \
  /opt/sfm/infra/scripts/restore.sh /var/backups/sfm/sfm-backup-YYYYmmddTHHMMSSZ
```

After the drill, remove only the drill project's volumes.

```sh
sudo docker compose -p sfm-drill -f /opt/sfm/infra/compose/prod/docker-compose.yml \
  --env-file /root/drill.env down -v
```
