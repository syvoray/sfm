-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- name: UpsertTag :one
INSERT INTO tags (id, space_id, name, normalized_name) VALUES ($1, $2, $3, $4)
ON CONFLICT (space_id, normalized_name) DO UPDATE SET name = tags.name
RETURNING id, name, (xmax = 0)::boolean AS created;

-- name: ListNodeTags :many
SELECT t.id AS tag_id, t.name, t.normalized_name, nt.source, nt.rejected
FROM node_tags nt JOIN tags t ON t.id = nt.tag_id
WHERE nt.node_id = $1
ORDER BY t.normalized_name;

-- name: ListTagsOfNodes :many
-- Visible (not rejected) tags of several nodes, for file views.
SELECT nt.node_id, t.name, nt.source
FROM node_tags nt JOIN tags t ON t.id = nt.tag_id
WHERE nt.node_id = ANY(sqlc.arg(node_ids)::uuid[]) AND NOT nt.rejected
ORDER BY nt.node_id, t.normalized_name;

-- name: UpsertNodeTag :exec
INSERT INTO node_tags (node_id, tag_id, source) VALUES ($1, $2, $3)
ON CONFLICT (node_id, tag_id) DO UPDATE SET source = EXCLUDED.source, rejected = false, updated_at = now();

-- name: RejectNodeTag :exec
UPDATE node_tags SET rejected = true, updated_at = now() WHERE node_id = $1 AND tag_id = $2 AND source = 'ai';

-- name: DeleteNodeTag :exec
DELETE FROM node_tags WHERE node_id = $1 AND tag_id = $2;

-- name: ListTagCounts :many
-- The tag catalogue of a space with the number of live files carrying each tag.
SELECT t.name, t.normalized_name,
       (SELECT count(*) FROM node_tags nt JOIN nodes n ON n.id = nt.node_id
        WHERE nt.tag_id = t.id AND NOT nt.rejected AND n.trashed_at IS NULL)::bigint AS files
FROM tags t
WHERE t.space_id = sqlc.arg(space_id)
  AND t.normalized_name LIKE sqlc.arg(name_prefix)::text || '%'
  AND t.normalized_name > sqlc.arg(after_name)::text
ORDER BY t.normalized_name
LIMIT sqlc.arg(page_limit);

-- name: TopTags :many
SELECT t.name FROM tags t
JOIN node_tags nt ON nt.tag_id = t.id AND NOT nt.rejected
JOIN nodes n ON n.id = nt.node_id AND n.trashed_at IS NULL
WHERE t.space_id = $1
GROUP BY t.id, t.name, t.normalized_name
ORDER BY count(*) DESC, t.normalized_name
LIMIT $2;

-- name: AddFavorite :execrows
INSERT INTO favorites (user_id, node_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: RemoveFavorite :execrows
DELETE FROM favorites WHERE user_id = $1 AND node_id = $2;

-- name: ListFavoritedBy :many
SELECT user_id FROM favorites WHERE node_id = $1 ORDER BY user_id;

-- name: ListFavoritesAmong :many
SELECT node_id FROM favorites WHERE user_id = $1 AND node_id = ANY(sqlc.arg(node_ids)::uuid[]);

-- name: GetFileRows :many
-- Live files among the given ids that sit in one of the given spaces, with their current version.
SELECT n.id, n.space_id, n.parent_id, n.name, n.created_by, n.created_at, n.updated_at,
       v.id AS version_id, v.version_no, v.blob_sha256, v.size, v.mime, v.client_mtime, v.media_kind, v.category
FROM nodes n
JOIN file_versions v ON v.id = n.current_version_id
WHERE n.id = ANY(sqlc.arg(node_ids)::uuid[]) AND n.space_id = ANY(sqlc.arg(space_ids)::uuid[])
  AND n.kind = 'file' AND n.trashed_at IS NULL;

-- name: ListFiles :many
-- Live files of the given spaces with optional filters. sort is 'recent', 'name' or 'size'; as in
-- ListChildren the key columns make every order ascending.
WITH listed AS (
    SELECT n.id,
           (CASE WHEN sqlc.arg(sort)::text = 'name' THEN n.normalized_name ELSE '' END)::text AS k_text,
           (CASE sqlc.arg(sort)::text
                WHEN 'recent' THEN -(extract(epoch FROM n.updated_at) * 1000000)::bigint
                WHEN 'size' THEN -v.size
                ELSE 0 END)::bigint AS k_num
    FROM nodes n
    JOIN file_versions v ON v.id = n.current_version_id
    WHERE n.space_id = ANY(sqlc.arg(space_ids)::uuid[]) AND n.kind = 'file' AND n.trashed_at IS NULL
      AND (sqlc.narg(media_kind)::text IS NULL OR v.media_kind = sqlc.narg(media_kind))
      AND (sqlc.narg(category)::text IS NULL OR v.category = sqlc.narg(category))
      AND (sqlc.narg(tag)::text IS NULL OR EXISTS (
            SELECT 1 FROM node_tags nt JOIN tags t ON t.id = nt.tag_id
            WHERE nt.node_id = n.id AND NOT nt.rejected AND t.normalized_name = sqlc.narg(tag)))
      AND (NOT sqlc.arg(favorites_only)::boolean OR EXISTS (
            SELECT 1 FROM favorites f WHERE f.node_id = n.id AND f.user_id = sqlc.arg(user_id)))
)
SELECT id, k_text, k_num FROM listed
WHERE NOT sqlc.arg(has_cursor)::boolean
   OR (k_text, k_num, id) > (sqlc.arg(cursor_text)::text, sqlc.arg(cursor_num)::bigint, sqlc.arg(cursor_id)::uuid)
ORDER BY k_text, k_num, id
LIMIT sqlc.arg(page_limit);
