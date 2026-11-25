-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
CREATE TABLE pipeline_runs (
    version_id uuid PRIMARY KEY REFERENCES file_versions (id) ON DELETE CASCADE,
    node_id    uuid NOT NULL REFERENCES nodes (id) ON DELETE CASCADE,
    status     text NOT NULL CHECK (status IN ('processing', 'ready', 'partial')),
    -- {"<stage>": {"state": "...", "reason": "...", "updated_at": "<RFC 3339>"}}
    stages     jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX pipeline_runs_node_idx ON pipeline_runs (node_id);
CREATE INDEX pipeline_runs_status_idx ON pipeline_runs (status);

CREATE TABLE artifacts (
    version_id uuid NOT NULL REFERENCES file_versions (id) ON DELETE CASCADE,
    kind       text NOT NULL,
    -- Exactly one is set: doc (jsonb) for small documents, body (gzip of the JSON) for large ones
    -- and for documents with a NUL character, which jsonb rejects.
    doc        jsonb,
    body       bytea,
    size       bigint NOT NULL, -- bytes of the uncompressed JSON
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (version_id, kind),
    CHECK ((doc IS NULL) <> (body IS NULL))
);

-- +goose Down
DROP TABLE artifacts;
DROP TABLE pipeline_runs;
