-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- name: ImportUserIDByEmail :one
-- users belongs to P02 part A; the contract has no lookup by e-mail.
SELECT id FROM users WHERE lower(email) = lower(sqlc.arg(email));

-- name: InsertImport :exec
INSERT INTO imports (id, user_id, dest_id, dest_path, source_dir)
VALUES (sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(dest_id), sqlc.arg(dest_path), sqlc.arg(source_dir));

-- name: GetImport :one
SELECT id, user_id, dest_id, dest_path, source_dir, state, files_imported, files_skipped,
       files_ignored, files_failed, bytes_imported, last_error
FROM imports WHERE id = sqlc.arg(id);

-- name: SetImportState :exec
UPDATE imports SET state = sqlc.arg(state), last_error = sqlc.arg(last_error), updated_at = now()
WHERE id = sqlc.arg(id);

-- name: SetImportCounts :exec
UPDATE imports
SET files_imported = sqlc.arg(files_imported), files_skipped = sqlc.arg(files_skipped),
    files_ignored = sqlc.arg(files_ignored), files_failed = sqlc.arg(files_failed),
    bytes_imported = sqlc.arg(bytes_imported), last_error = sqlc.arg(last_error), updated_at = now()
WHERE id = sqlc.arg(id);

-- name: GetImportEntry :one
SELECT size, mtime, sha256, state, node_id FROM import_entries
WHERE dest_id = sqlc.arg(dest_id) AND source_path = sqlc.arg(source_path);

-- name: UpsertImportEntry :exec
INSERT INTO import_entries (dest_id, source_path, size, mtime, sha256, state, node_id)
VALUES (sqlc.arg(dest_id), sqlc.arg(source_path), sqlc.arg(size), sqlc.arg(mtime), sqlc.arg(sha256), sqlc.arg(state),
        sqlc.narg(node_id))
ON CONFLICT (dest_id, source_path)
DO UPDATE SET size = EXCLUDED.size, mtime = EXCLUDED.mtime, sha256 = EXCLUDED.sha256,
              state = EXCLUDED.state, node_id = EXCLUDED.node_id, updated_at = now();
