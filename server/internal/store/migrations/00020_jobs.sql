-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
CREATE TABLE jobs (
    id          uuid PRIMARY KEY,
    kind        text NOT NULL,
    payload     jsonb NOT NULL,
    state       text NOT NULL DEFAULT 'queued'
                CHECK (state IN ('queued', 'running', 'parked', 'done', 'failed')),
    priority    integer NOT NULL,
    attempt     integer NOT NULL DEFAULT 0,
    run_at      timestamptz NOT NULL DEFAULT now(),
    unique_key  text NOT NULL DEFAULT '',
    -- No foreign key: the queue also runs jobs that are not about files, purges never wait on it,
    -- and a job whose node is gone ends without doing anything.
    node_id     uuid,
    park_reason text NOT NULL DEFAULT '',
    locked_by   text NOT NULL DEFAULT '',
    locked_at   timestamptz,
    last_error  text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz
);

-- At most one queued or parked job per (kind, unique_key): enqueueing again moves run_at.
CREATE UNIQUE INDEX jobs_unique_key_idx ON jobs (kind, unique_key)
    WHERE unique_key <> '' AND state IN ('queued', 'parked');
-- The claim query: due jobs of one kind, highest priority first, then oldest.
CREATE INDEX jobs_claim_idx ON jobs (kind, priority DESC, run_at, id) WHERE state = 'queued';
CREATE INDEX jobs_running_idx ON jobs (locked_at) WHERE state = 'running';
CREATE INDEX jobs_parked_idx ON jobs (park_reason) WHERE state = 'parked';
CREATE INDEX jobs_finished_idx ON jobs (finished_at) WHERE state IN ('done', 'failed');

-- Last run of each periodic task (Queue.Every), shared by every worker.
CREATE TABLE job_schedules (
    name        text PRIMARY KEY,
    last_run_at timestamptz NOT NULL,
    last_error  text NOT NULL DEFAULT ''
);

-- +goose Down
DROP TABLE job_schedules;
DROP TABLE jobs;
