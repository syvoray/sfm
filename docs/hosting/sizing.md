# Sizing

## Vector index (Qdrant)

| Dimensions | Disk per million chunks | Memory per million chunks |
|---|---|---|
| 4096 | 16 GB | 4 GB |
| 2048 | 8 GB | 2 GB |
| 1024 | 4 GB | 1 GB |

Qdrant keeps original vectors on disk and a quantized copy in memory. These estimates depend on
the embedding dimension. A Matryoshka embedding model can use a lower dimension set with
`SFM_EMBED_DIMENSIONS`. Account separately for payloads and indexes, and allow extra disk while
reindexing builds a second collection.

SFM v1 targets up to about 200,000 files and 3 million chunks. At that target, 4096 dimensions
need about 48 GB of disk and 12 GB of memory for Qdrant. At 1024 dimensions the estimates are
12 GB and 3 GB. The default `SFM_MEM_QDRANT=4g` is on the order of one million chunks at 4096
dimensions. Set the limit above the estimated working set to allow for overhead and peak use.

## Files and database

The `data` volume stores each distinct file payload once. Budget for the current contents, older
versions (up to 10 per file by default, set with `SFM_VERSION_KEEP`) and trash until it is purged
after 30 days by default (`SFM_TRASH_RETENTION=720h`). PostgreSQL stores metadata and extracted
text. Each retained backup uses space for a database dump and an archive of the data volume.

## Memory limits

| Service | Setting | Default |
|---|---|---:|
| Server | `SFM_MEM_SERVER` | `1g` |
| Worker | `SFM_MEM_WORKER` | `4g` |
| PostgreSQL | `SFM_MEM_POSTGRES` | `2g` |
| Bundled Qdrant | `SFM_MEM_QDRANT` | `4g` |
| Tika | `SFM_MEM_TIKA` | `2g` |
| Caddy proxy | Fixed in Compose | `256m` |

Leave memory for the host operating system and any other workloads. See
[runtime limits and diagnostics](operations.md#restarts-and-limits).

## AI hardware

Size model runtimes separately from the SFM stack, even when they run on the same machine.
See the [AI recipes](ai-recipes.md) and the [local AI kit](../../infra/models/README.md) for
runtime, model and accelerator choices.
