-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- name: EnqueueJob :one
INSERT INTO jobs (id, kind, payload, priority, run_at, unique_key, node_id)
VALUES (sqlc.arg(id), sqlc.arg(kind), sqlc.arg(payload), sqlc.arg(priority),
        now() + make_interval(secs => sqlc.arg(delay_seconds)::float8), sqlc.arg(unique_key), sqlc.narg(node_id))
ON CONFLICT (kind, unique_key) WHERE unique_key <> '' AND state IN ('queued', 'parked')
DO UPDATE SET run_at     = EXCLUDED.run_at,
              priority   = GREATEST(jobs.priority, EXCLUDED.priority),
              updated_at = now()
RETURNING id;

-- name: NotifyJobs :exec
SELECT pg_notify('sfm_jobs', sqlc.arg(kind)::text);

-- name: ClaimJobs :many
WITH next AS (
    SELECT j.id
    FROM jobs j
    WHERE j.state = 'queued' AND j.kind = sqlc.arg(kind) AND j.run_at <= now()
    ORDER BY j.priority DESC, j.run_at, j.id
    LIMIT sqlc.arg(max_jobs)
    FOR UPDATE SKIP LOCKED
)
UPDATE jobs
SET state = 'running', attempt = jobs.attempt + 1, locked_by = sqlc.arg(worker_id),
    locked_at = now(), updated_at = now()
FROM next
WHERE jobs.id = next.id
RETURNING jobs.id, jobs.kind, jobs.payload, jobs.attempt, jobs.priority, jobs.node_id;

-- name: FinishJob :execrows
UPDATE jobs
SET state = 'done', locked_by = '', locked_at = NULL, last_error = '',
    finished_at = now(), updated_at = now()
WHERE id = sqlc.arg(id) AND state = 'running' AND locked_by = sqlc.arg(worker_id);

-- name: FailJob :execrows
UPDATE jobs
SET state = 'failed', locked_by = '', locked_at = NULL, last_error = sqlc.arg(last_error),
    finished_at = now(), updated_at = now()
WHERE id = sqlc.arg(id) AND state = 'running' AND locked_by = sqlc.arg(worker_id);

-- name: RequeueJob :execrows
-- Back to the queue after a failed attempt (attempt_delta 0) or an interrupted one (attempt_delta -1).
-- When a newer queued or parked job has the same key, this one is finished instead: the newer one
-- does the work and the unique index stays valid.
UPDATE jobs
SET state = CASE WHEN dup.found THEN 'done' ELSE 'queued' END,
    finished_at = CASE WHEN dup.found THEN now() END,
    attempt = jobs.attempt + sqlc.arg(attempt_delta)::int,
    run_at = now() + make_interval(secs => sqlc.arg(delay_seconds)::float8),
    locked_by = '', locked_at = NULL, last_error = sqlc.arg(last_error), updated_at = now()
FROM (SELECT EXISTS (
          SELECT 1 FROM jobs o
          JOIN jobs me ON me.id = sqlc.arg(id)
          WHERE o.kind = me.kind AND o.unique_key = me.unique_key AND me.unique_key <> ''
            AND o.state IN ('queued', 'parked') AND o.id <> me.id) AS found) dup
WHERE jobs.id = sqlc.arg(id) AND jobs.state = 'running' AND jobs.locked_by = sqlc.arg(worker_id);

-- name: ParkJob :execrows
UPDATE jobs
SET state = CASE WHEN dup.found THEN 'done' ELSE 'parked' END,
    finished_at = CASE WHEN dup.found THEN now() END,
    park_reason = CASE WHEN dup.found THEN '' ELSE sqlc.arg(reason)::text END,
    attempt = jobs.attempt - 1,
    locked_by = '', locked_at = NULL, updated_at = now()
FROM (SELECT EXISTS (
          SELECT 1 FROM jobs o
          JOIN jobs me ON me.id = sqlc.arg(id)
          WHERE o.kind = me.kind AND o.unique_key = me.unique_key AND me.unique_key <> ''
            AND o.state IN ('queued', 'parked') AND o.id <> me.id) AS found) dup
WHERE jobs.id = sqlc.arg(id) AND jobs.state = 'running' AND jobs.locked_by = sqlc.arg(worker_id);

-- name: SupersedeJob :execrows
-- Fallback when RequeueJob or ParkJob lose a race with a concurrent enqueue of the same key (23505).
UPDATE jobs
SET state = 'done', locked_by = '', locked_at = NULL, finished_at = now(), updated_at = now(),
    last_error = 'superseded by a newer job with the same key'
WHERE id = sqlc.arg(id) AND state = 'running' AND locked_by = sqlc.arg(worker_id);

-- name: ReleaseParkedJobs :many
UPDATE jobs
SET state = 'queued', park_reason = '', run_at = now(), updated_at = now()
WHERE state = 'parked' AND park_reason = sqlc.arg(reason)
RETURNING kind;

-- name: GetJob :one
SELECT id, kind, payload, state, attempt, priority, run_at, unique_key, node_id, park_reason, locked_by, last_error
FROM jobs WHERE id = sqlc.arg(id);

-- name: HeartbeatJobs :execrows
-- Renews the jobs this worker is executing right now (ids). A running row of this worker that it
-- no longer executes (its outcome could not be written, or the reply to its claim was lost) gets
-- no heartbeat, so ReclaimStaleJobs takes it back like the job of a dead worker.
UPDATE jobs SET locked_at = now()
WHERE state = 'running' AND locked_by = sqlc.arg(worker_id) AND id = ANY(sqlc.arg(ids)::uuid[]);

-- name: ReclaimStaleJobs :many
-- Running jobs without a heartbeat for stale_seconds. Per (kind, unique_key) the newest one goes
-- back to the queue, unless a queued or parked job with that key already exists; every other one
-- is finished as superseded (jobs without a key are each their own group). The attempt stays
-- consumed, so a job that kills its worker every time ends failed (Run checks Attempt >
-- MaxAttempts at claim). One statement, one now(): a job is stale for both decisions or for none.
WITH stale AS (
    SELECT id, kind, unique_key, created_at
    FROM jobs
    WHERE state = 'running'
      AND locked_at < now() - make_interval(secs => sqlc.arg(stale_seconds)::float8)
    FOR UPDATE SKIP LOCKED
), ranked AS (
    SELECT s.id,
           row_number() OVER (
               PARTITION BY s.kind, CASE WHEN s.unique_key = '' THEN s.id::text ELSE s.unique_key END
               ORDER BY s.created_at DESC, s.id DESC
           ) = 1
           AND NOT (s.unique_key <> '' AND EXISTS (
               SELECT 1 FROM jobs w
               WHERE w.kind = s.kind AND w.unique_key = s.unique_key AND w.state IN ('queued', 'parked')
           )) AS back
    FROM stale s
)
UPDATE jobs
SET state = CASE WHEN r.back THEN 'queued' ELSE 'done' END,
    locked_by = '', locked_at = NULL, updated_at = now(),
    run_at = CASE WHEN r.back THEN now() ELSE jobs.run_at END,
    finished_at = CASE WHEN r.back THEN NULL ELSE now() END,
    last_error = CASE WHEN r.back THEN 'worker lost'
                      ELSE 'worker lost; superseded by a newer job with the same key' END
FROM ranked r
WHERE jobs.id = r.id
RETURNING jobs.id, jobs.kind, r.back::boolean AS requeued;

-- name: TryLockSchedule :one
SELECT pg_try_advisory_xact_lock(hashtextextended('sfm.schedule:' || sqlc.arg(name)::text, 0)) AS locked;

-- name: ScheduleIsDue :one
SELECT NOT EXISTS (
    SELECT 1 FROM job_schedules
    WHERE name = sqlc.arg(name)
      AND last_run_at > now() - make_interval(secs => sqlc.arg(interval_seconds)::float8)
) AS due;

-- name: TouchSchedule :exec
INSERT INTO job_schedules (name, last_run_at, last_error)
VALUES (sqlc.arg(name), now(), sqlc.arg(last_error))
ON CONFLICT (name) DO UPDATE SET last_run_at = now(), last_error = EXCLUDED.last_error;

-- name: GetSchedule :one
SELECT name, last_run_at, last_error FROM job_schedules WHERE name = sqlc.arg(name);

-- name: DeleteFinishedJobs :execrows
DELETE FROM jobs
WHERE (state = 'done' AND finished_at < now() - make_interval(secs => sqlc.arg(done_seconds)::float8))
   OR (state = 'failed' AND finished_at < now() - make_interval(secs => sqlc.arg(failed_seconds)::float8));

-- name: JobStateCounts :many
SELECT kind, state, count(*)::bigint AS jobs,
       COALESCE(EXTRACT(EPOCH FROM now() - min(run_at) FILTER (WHERE state = 'queued' AND run_at <= now())), 0)::float8
           AS oldest_due_seconds
FROM jobs
GROUP BY kind, state
ORDER BY kind, state;

-- name: ParkedJobCounts :many
SELECT park_reason, count(*)::bigint AS jobs
FROM jobs
WHERE state = 'parked'
GROUP BY park_reason
ORDER BY park_reason;
