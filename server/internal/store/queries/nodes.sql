-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- name: CreateSpace :exec
INSERT INTO spaces (id, kind, owner_id, name, metadata_language) VALUES ($1, $2, $3, $4, $5);

-- name: AddSpaceMember :exec
INSERT INTO space_members (space_id, user_id, role) VALUES ($1, $2, $3);

-- name: GetSpace :one
SELECT * FROM spaces WHERE id = $1;

-- name: GetPersonalSpaceID :one
SELECT id FROM spaces WHERE owner_id = $1 AND kind = 'personal';

-- name: LockSpace :one
-- Every transaction that changes a space's tree takes this lock first. NO KEY UPDATE: tree
-- transactions still queue behind each other, but rows that only reference the space (a tag
-- created on its own) do not wait for, or deadlock with, them.
SELECT id FROM spaces WHERE id = $1 FOR NO KEY UPDATE;

-- name: GetMemberRole :one
-- The role of an enabled user in a space.
SELECT m.role FROM space_members m
JOIN users u ON u.id = m.user_id
WHERE m.space_id = $1 AND m.user_id = $2 AND u.disabled_at IS NULL;

-- name: ListSpacesForUser :many
SELECT s.id, s.kind, s.name, s.metadata_language, m.role, r.id AS root_id
FROM space_members m
JOIN spaces s ON s.id = m.space_id
JOIN nodes r ON r.space_id = s.id AND r.parent_id IS NULL
WHERE m.user_id = $1
ORDER BY (s.kind = 'personal') DESC, s.name, s.id;

-- name: ListAccessibleSpaceIDs :many
-- The spaces of an enabled user: a disabled one has none, so their content links stop working.
SELECT m.space_id FROM space_members m
JOIN users u ON u.id = m.user_id
WHERE m.user_id = $1 AND u.disabled_at IS NULL
ORDER BY m.space_id;

-- name: InsertNode :exec
INSERT INTO nodes (id, space_id, parent_id, kind, name, normalized_name, current_version_id, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: GetNode :one
SELECT * FROM nodes WHERE id = $1;

-- name: GetSpaceRoot :one
SELECT * FROM nodes WHERE space_id = $1 AND parent_id IS NULL;

-- name: GetLiveChild :one
SELECT * FROM nodes WHERE parent_id = $1 AND normalized_name = $2 AND trashed_at IS NULL;

-- name: ListAncestors :many
-- The chain from the space root down to the node itself.
WITH RECURSIVE up AS (
    SELECT n.id, n.parent_id, n.name, n.trashed_at, 0 AS depth FROM nodes n WHERE n.id = $1
    UNION ALL
    SELECT p.id, p.parent_id, p.name, p.trashed_at, up.depth + 1 FROM nodes p JOIN up ON p.id = up.parent_id
)
SELECT id, name, trashed_at FROM up ORDER BY depth DESC;

-- name: RenameNode :exec
UPDATE nodes SET name = $2, normalized_name = $3, updated_at = now() WHERE id = $1;

-- name: MoveNode :exec
UPDATE nodes SET parent_id = $2, name = $3, normalized_name = $4, updated_at = now() WHERE id = $1;

-- name: TrashSubtree :many
-- Trashes a node and its live descendants. Descendants already in the trash keep their own root.
WITH RECURSIVE sub AS (
    SELECT n.id FROM nodes n WHERE n.id = sqlc.arg(root_id)
    UNION ALL
    SELECT c.id FROM nodes c JOIN sub ON c.parent_id = sub.id WHERE c.trashed_at IS NULL
)
UPDATE nodes SET trashed_at = now(), trash_root_id = sqlc.arg(root_id), updated_at = now()
WHERE id IN (SELECT id FROM sub) AND trashed_at IS NULL
RETURNING id;

-- name: RestoreTrashRoot :many
UPDATE nodes SET trashed_at = NULL, trash_root_id = NULL, updated_at = now()
WHERE trash_root_id = $1
RETURNING id;

-- name: ListTrash :many
-- Trash roots of the given spaces, newest first.
SELECT n.*, COALESCE(v.size, 0)::bigint AS size, COALESCE(v.mime, '')::text AS mime
FROM nodes n
LEFT JOIN file_versions v ON v.id = n.current_version_id
WHERE n.space_id = ANY(sqlc.arg(space_ids)::uuid[]) AND n.trash_root_id = n.id
  AND (NOT sqlc.arg(has_cursor)::boolean
       OR (n.trashed_at, n.id) < (sqlc.arg(cursor_at)::timestamptz, sqlc.arg(cursor_id)::uuid))
ORDER BY n.trashed_at DESC, n.id DESC
LIMIT sqlc.arg(page_limit);

-- name: ListExpiredTrashRoots :many
SELECT id, space_id FROM nodes
WHERE trash_root_id = id AND trashed_at < sqlc.arg(cutoff)
ORDER BY trashed_at
LIMIT sqlc.arg(page_limit);

-- name: ListSubtree :many
-- A node and all its descendants, parents before children. With live_only, trashed descendants
-- (and everything below them) are left out.
WITH RECURSIVE sub AS (
    SELECT n.id, n.parent_id, n.kind, n.name, n.normalized_name, n.current_version_id, 0 AS depth
    FROM nodes n WHERE n.id = sqlc.arg(root_id)
    UNION ALL
    SELECT c.id, c.parent_id, c.kind, c.name, c.normalized_name, c.current_version_id, sub.depth + 1
    FROM nodes c JOIN sub ON c.parent_id = sub.id
    WHERE NOT sqlc.arg(live_only)::boolean OR c.trashed_at IS NULL
)
SELECT sub.id, sub.parent_id, sub.kind, sub.name, sub.normalized_name,
       v.blob_sha256, v.size, v.mime, v.client_mtime
FROM sub
LEFT JOIN file_versions v ON v.id = sub.current_version_id
ORDER BY sub.depth, sub.id;

-- name: DeleteNodes :exec
DELETE FROM nodes WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: ListBlobsOfNodes :many
SELECT DISTINCT blob_sha256 FROM file_versions WHERE node_id = ANY(sqlc.arg(node_ids)::uuid[]);

-- name: ListChildren :many
-- Live children of a folder, folders first. sort is 'name', 'recent' or 'size'; the key columns
-- make every order ascending so that one keyset predicate serves all three.
WITH listed AS (
    SELECT n.*, COALESCE(v.size, 0)::bigint AS size, COALESCE(v.mime, '')::text AS mime,
           (CASE WHEN n.kind = 'folder' THEN 0 ELSE 1 END)::int AS k_kind,
           (CASE WHEN sqlc.arg(sort)::text = 'name' THEN n.normalized_name ELSE '' END)::text AS k_text,
           (CASE sqlc.arg(sort)::text
                WHEN 'recent' THEN -(extract(epoch FROM n.updated_at) * 1000000)::bigint
                WHEN 'size' THEN -COALESCE(v.size, 0)
                ELSE 0 END)::bigint AS k_num
    FROM nodes n
    LEFT JOIN file_versions v ON v.id = n.current_version_id
    WHERE n.parent_id = sqlc.arg(parent_id) AND n.trashed_at IS NULL
)
SELECT * FROM listed
WHERE NOT sqlc.arg(has_cursor)::boolean
   OR (k_kind, k_text, k_num, id) > (sqlc.arg(cursor_kind)::int, sqlc.arg(cursor_text)::text, sqlc.arg(cursor_num)::bigint, sqlc.arg(cursor_id)::uuid)
ORDER BY k_kind, k_text, k_num, id
LIMIT sqlc.arg(page_limit);

-- name: ListAncestorsOfNodes :many
-- For each start node, its chain from the space root down to the node itself (root first).
WITH RECURSIVE up AS (
    SELECT n.id AS start_id, n.id, n.parent_id, n.name, 0 AS depth
    FROM nodes n WHERE n.id = ANY(sqlc.arg(node_ids)::uuid[])
    UNION ALL
    SELECT up.start_id, p.id, p.parent_id, p.name, up.depth + 1
    FROM nodes p JOIN up ON p.id = up.parent_id
)
SELECT start_id, id, name FROM up ORDER BY start_id, depth DESC;
