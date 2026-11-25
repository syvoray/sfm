# Privacy

## What leaves this host

| Destination | When | What is sent |
|---|---|---|
| External AI connection | An administrator confirms the connection and assigns a role to it | `chat`: file text, notes and, in Ask, the question and retrieved passages. `vision`: images, scanned pages and video frames. `asr`: audio. `embed`: chunks and queries. `rerank`: queries and candidate passages. |
| Local AI connection | A role runs against a configured runtime on this host or your network | The same data for each role. A local gateway can forward requests to a cloud service outside SFM's control. |
| Your Qdrant instance | You configure it as the vector database | File metadata, text chunks and vectors for the index. |
| ACME certificate authority | The proxy obtains or renews a certificate in `tls-auto` | The domain name and the ACME account email. |
| Container registry | The first start, `prod.sh pull`, or `upgrade.sh` downloads images | Image names and tags in the pull requests. File contents and index data stay on the host. |

No telemetry is sent by SFM. The bundled Qdrant sets `QDRANT__TELEMETRY_DISABLED=true`. Qdrant
and PostgreSQL use an internal backend network, and Tika uses its own internal network.
OCSP stapling is disabled in both TLS modes. The proxy makes no outbound calls in `http` or
`tls-provided`. In `tls-auto`, it contacts the configured ACME authority.

## Switches

- Set `SFM_AI_EXTERNAL=deny` to allow only local AI destinations. SFM checks resolved addresses
  at connection time and does not follow AI redirects to another host.
- Use `SFM_AI_LOCAL_HOSTS` for trusted hostnames, addresses or CIDR ranges in private networks
  outside the usual ranges. Anyone controlling an allowed gateway can decide where it forwards.
- SFM asks for confirmation before using an external role and requires a daily budget per
  connection and role. If an edited URL changes locality to external, confirm it again. The
  configured ingestion budget pauses background work at its limit.
- Query understanding has its own switch. It defaults to off when `chat` is external. Review the
  placement of `embed` and `rerank` separately because those roles also receive queries.
- The apps always show the locality of each AI role. Cloud presets select the provider's most
  private available setting, such as limiting OpenRouter routing to providers that deny data
  collection.

See [AI recipes](ai-recipes.md) and [external Qdrant settings](vector-database.md).

## Keys and secrets

SFM encrypts provider credentials in PostgreSQL with AES-GCM using `SFM_SECRET_KEY`. The API
never returns credential values. Backups keep the encrypted credentials. Keep the original key
outside the host for a restore. If it is lost, the provider credentials require re-entry and a
backup created with that key cannot be restored by `restore.sh`.

Restrict access to the production `.env`, the provider settings file `config/ai.env` if you use
bootstrap, and backup copies. See [Backup and restore](backup-restore.md).
