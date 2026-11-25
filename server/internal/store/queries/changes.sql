-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- name: LockChanges :exec
-- Makes seq order equal commit order: appenders queue here until the previous one commits.
SELECT pg_advisory_xact_lock(7310002);

-- name: InsertChange :one
INSERT INTO changes (space_id, node_id, op) VALUES ($1, $2, $3) RETURNING seq;

-- name: InsertChanges :one
WITH ins AS (
    INSERT INTO changes (space_id, node_id, op)
    SELECT sqlc.arg(space_id), n, sqlc.arg(op) FROM unnest(sqlc.arg(node_ids)::uuid[]) WITH ORDINALITY AS t (n, ord)
    ORDER BY ord
    RETURNING seq
)
SELECT COALESCE(max(seq), 0)::bigint FROM ins;

-- name: ReadChangesAfter :many
SELECT seq, space_id, node_id, op, at FROM changes
WHERE seq > sqlc.arg(after_seq)
ORDER BY seq
LIMIT sqlc.arg(page_limit);

-- name: ChangesHead :one
SELECT COALESCE(max(seq), 0)::bigint FROM changes;
