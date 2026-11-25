-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- Read-only queries on the nodes table of P02 (columns id, space_id, parent_id, kind, name, trashed_at).

-- name: ListFileNodesAfter :many
SELECT id FROM nodes WHERE kind = 'file' AND id > @after ORDER BY id LIMIT @max_rows;

-- name: CountFileNodes :one
SELECT count(*) FROM nodes WHERE kind = 'file';

-- name: ExistingNodes :many
SELECT id FROM nodes WHERE id = ANY(@ids::uuid[]);

-- True when the node or any of its ancestors is in the trash.
-- name: EffectiveTrashed :one
WITH RECURSIVE up AS (
    SELECT n.id, n.parent_id, n.trashed_at FROM nodes n WHERE n.id = @node_id
    UNION ALL
    SELECT p.id, p.parent_id, p.trashed_at FROM nodes p JOIN up ON p.id = up.parent_id
)
SELECT coalesce(bool_or(up.trashed_at IS NOT NULL), false)::boolean AS trashed FROM up;

-- Every file below a folder. rel_ids are the folders strictly below the folder down to the file's
-- parent; rel_names the names from just below the folder down to the file itself; trashed whether
-- the file or one of the rel_ids folders is in the trash.
-- name: ListSubtreeFiles :many
WITH RECURSIVE down AS (
    SELECT c.id, c.kind, ARRAY[]::uuid[] AS rel_ids, ARRAY[c.name]::text[] AS rel_names,
           (c.trashed_at IS NOT NULL) AS trashed
    FROM nodes c WHERE c.parent_id = @folder_id::uuid
    UNION ALL
    SELECT c.id, c.kind, d.rel_ids || d.id, d.rel_names || c.name, d.trashed OR c.trashed_at IS NOT NULL
    FROM nodes c JOIN down d ON c.parent_id = d.id
    WHERE d.kind = 'folder'
)
SELECT down.id, down.rel_ids::uuid[] AS rel_ids, down.rel_names::text[] AS rel_names, down.trashed::boolean AS trashed
FROM down
WHERE down.kind = 'file'
ORDER BY down.id;

-- media_kind and category of a version (P02 part A columns, filled by the probe and the analysis); '' while unknown.
-- name: VersionLabels :one
SELECT coalesce(v.media_kind, '')::text AS media_kind, coalesce(v.category, '')::text AS category
FROM file_versions v
WHERE v.id = @version_id;
