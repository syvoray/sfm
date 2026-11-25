-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- name: InsertPipelineRun :execrows
INSERT INTO pipeline_runs (version_id, node_id, status, stages)
VALUES (sqlc.arg(version_id), sqlc.arg(node_id), 'processing', sqlc.arg(stages))
ON CONFLICT (version_id) DO NOTHING;

-- name: GetPipelineRun :one
SELECT version_id, node_id, status, stages FROM pipeline_runs WHERE version_id = sqlc.arg(version_id);

-- name: LockPipelineRun :one
SELECT version_id, node_id, status, stages FROM pipeline_runs
WHERE version_id = sqlc.arg(version_id) FOR UPDATE;

-- name: UpdatePipelineRun :exec
UPDATE pipeline_runs SET status = sqlc.arg(status), stages = sqlc.arg(stages), updated_at = now()
WHERE version_id = sqlc.arg(version_id);

-- name: ListPipelineRuns :many
SELECT version_id, node_id, status, stages FROM pipeline_runs
WHERE version_id = ANY(sqlc.arg(version_ids)::uuid[]);

-- name: PipelineStatusCounts :many
SELECT status, count(*)::bigint AS runs FROM pipeline_runs GROUP BY status ORDER BY status;

-- name: UpsertArtifact :exec
INSERT INTO artifacts (version_id, kind, doc, body, size)
VALUES (sqlc.arg(version_id), sqlc.arg(kind), sqlc.narg(doc), sqlc.narg(body), sqlc.arg(size))
ON CONFLICT (version_id, kind)
DO UPDATE SET doc = EXCLUDED.doc, body = EXCLUDED.body, size = EXCLUDED.size, updated_at = now();

-- name: GetArtifact :one
SELECT doc, body FROM artifacts WHERE version_id = sqlc.arg(version_id) AND kind = sqlc.arg(kind);

-- name: CurrentVersionsWithoutRun :many
-- Live files whose current version has no pipeline run (stored before this plan, for example).
SELECT n.id AS node_id, n.current_version_id::uuid AS version_id
FROM nodes n
LEFT JOIN pipeline_runs r ON r.version_id = n.current_version_id
WHERE n.current_version_id IS NOT NULL AND n.trashed_at IS NULL AND r.version_id IS NULL
ORDER BY n.id
LIMIT sqlc.arg(max_rows);
