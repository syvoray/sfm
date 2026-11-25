-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- name: CreateUpload :exec
INSERT INTO uploads (id, token_hash, user_id, parent_id, name, mime, client_mtime, on_conflict, device, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: GetUploadByToken :one
SELECT * FROM uploads WHERE token_hash = $1;

-- name: LockUploadByToken :one
SELECT * FROM uploads WHERE token_hash = $1 FOR UPDATE;

-- name: CompleteUpload :exec
UPDATE uploads SET completed_at = now(), node_id = $2, version_id = $3, size = $4 WHERE id = $1;

-- name: DeleteUpload :exec
DELETE FROM uploads WHERE id = $1;

-- name: DeleteExpiredUploads :execrows
DELETE FROM uploads WHERE expires_at < sqlc.arg(now);
