-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- name: UpsertBlob :exec
-- Registers the blob and takes its row lock, which the blob delete gate also takes.
INSERT INTO blobs (sha256, size, storage_key) VALUES ($1, $2, $3)
ON CONFLICT (sha256) DO UPDATE SET size = blobs.size;

-- name: LockBlob :one
SELECT sha256 FROM blobs WHERE sha256 = $1 FOR UPDATE;

-- name: BlobIsReferenced :one
SELECT EXISTS (SELECT 1 FROM file_versions WHERE blob_sha256 = $1);

-- name: DeleteBlob :exec
DELETE FROM blobs WHERE sha256 = $1;

-- name: InsertVersion :exec
INSERT INTO file_versions (id, node_id, version_no, blob_sha256, size, mime, client_mtime, device, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: NextVersionNo :one
SELECT (COALESCE(max(version_no), 0) + 1)::int FROM file_versions WHERE node_id = $1;

-- name: SetCurrentVersion :exec
UPDATE nodes SET current_version_id = $2, updated_at = now() WHERE id = $1;

-- name: GetVersion :one
SELECT * FROM file_versions WHERE id = $1;

-- name: GetCurrentVersion :one
SELECT v.* FROM file_versions v JOIN nodes n ON n.current_version_id = v.id WHERE n.id = $1;

-- name: ListVersions :many
SELECT * FROM file_versions WHERE node_id = $1 ORDER BY version_no DESC;

-- name: ListPrunableVersions :many
-- Versions beyond the newest keep of their file. The current version is always the newest.
SELECT id, node_id, blob_sha256 FROM (
    SELECT v.id, v.node_id, v.blob_sha256,
           row_number() OVER (PARTITION BY v.node_id ORDER BY v.version_no DESC) AS rn
    FROM file_versions v
) ranked
WHERE rn > sqlc.arg(keep)::int
ORDER BY node_id, id
LIMIT sqlc.arg(page_limit);

-- name: DeleteVersions :exec
DELETE FROM file_versions WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: SetVersionMediaKind :one
-- Sets a version's media kind and returns its node and space; changed is false when the version
-- already had that kind, so the caller logs nothing. prev is the row as it was before the update.
UPDATE file_versions v
SET media_kind = sqlc.arg(media_kind)::text
FROM file_versions prev
JOIN nodes n ON n.id = prev.node_id
WHERE v.id = sqlc.arg(id) AND prev.id = v.id
RETURNING n.id AS node_id, n.space_id, (prev.media_kind IS DISTINCT FROM sqlc.arg(media_kind)::text)::boolean AS changed;

-- name: SetVersionCategory :one
-- Sets a version's category (NULL clears it); same result as SetVersionMediaKind.
UPDATE file_versions v
SET category = sqlc.narg(category)::text
FROM file_versions prev
JOIN nodes n ON n.id = prev.node_id
WHERE v.id = sqlc.arg(id) AND prev.id = v.id
RETURNING n.id AS node_id, n.space_id, (prev.category IS DISTINCT FROM sqlc.narg(category)::text)::boolean AS changed;

-- name: ListUnreferencedBlobs :many
-- Blobs no file version uses any more, oldest first: left behind by a purge that stopped halfway.
-- The recordings of voice notes (P05) are left out: they are in use, and since none is ever a
-- version's, they would fill every page and hide the blobs really left behind.
SELECT b.sha256 FROM blobs b
WHERE NOT EXISTS (SELECT 1 FROM file_versions v WHERE v.blob_sha256 = b.sha256)
  AND NOT EXISTS (SELECT 1 FROM notes n WHERE n.audio_sha256 = b.sha256)
ORDER BY b.created_at
LIMIT sqlc.arg(page_limit);
