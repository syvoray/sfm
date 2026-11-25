-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- name: ListChunksByNode :many
SELECT * FROM chunks WHERE node_id = $1 ORDER BY kind, ordinal, id;

-- name: ListChunksByIDs :many
SELECT * FROM chunks WHERE id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY id;

-- name: ListChunksAfter :many
SELECT * FROM chunks WHERE id > sqlc.arg(after_id)::uuid ORDER BY id LIMIT sqlc.arg(page_size);

-- name: CountChunks :one
SELECT count(*) FROM chunks;

-- name: ListVersionChunkKeys :many
-- The content, transcript and visual chunks of a file, whatever version they came from.
SELECT id, version_id, ordinal FROM chunks WHERE node_id = $1 AND note_id IS NULL;

-- name: ListNoteChunkKeys :many
SELECT id, version_id, ordinal FROM chunks WHERE note_id = $1;

-- name: DeleteChunksByIDs :execrows
DELETE FROM chunks WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: UpsertChunk :exec
-- The id is derived from the passage itself, so a conflict is the same passage: only its version
-- and position can change.
INSERT INTO chunks (id, node_id, version_id, note_id, kind, ordinal, heading, text, locator)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (id) DO UPDATE SET version_id = EXCLUDED.version_id, ordinal = EXCLUDED.ordinal;
