-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- name: ListPendingAIJobs :many
-- The queued and parked jobs of the stages that call a model, with what the cost estimate shown
-- before an AI role is bound needs (pipeline.PendingWork): the probe of the job's version, or the
-- length of the job's voice note. OFFSET 0 keeps the filter ahead of the payload casts.
SELECT j.kind,
       coalesce(p.doc->>'MediaKind', '')::text AS media_kind,
       coalesce((p.doc->>'DurationMS')::bigint, n.duration_ms, 0)::bigint AS duration_ms,
       coalesce((p.doc->>'Pages')::int, 0)::int AS pages
FROM (
    SELECT kind, payload FROM jobs
    WHERE state IN ('queued', 'parked')
      AND kind IN ('analyze', 'describe', 'transcribe', 'note_transcribe')
    OFFSET 0
) j
LEFT JOIN artifacts p ON p.kind = 'probe' AND p.version_id = (j.payload->>'version_id')::uuid
LEFT JOIN notes n ON n.id = (j.payload->>'note_id')::uuid;

-- name: ListReanalysisTargets :many
-- The current version of every live file, optionally only of one space and only of one category
-- (the column files.SetCategory keeps on the version), for POST /v1/admin/reanalyze.
SELECT n.id AS node_id, v.id AS version_id
FROM nodes n
JOIN file_versions v ON v.id = n.current_version_id
WHERE n.kind = 'file' AND n.trashed_at IS NULL
  AND (sqlc.narg(space_id)::uuid IS NULL OR n.space_id = sqlc.narg(space_id)::uuid)
  AND (sqlc.narg(category)::text IS NULL OR v.category = sqlc.narg(category)::text)
ORDER BY n.id;

-- name: DatabaseNow :one
-- The database clock, the one every process shares: an analysis run takes its start from it.
SELECT clock_timestamp()::timestamptz AS now;
