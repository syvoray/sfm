-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
CREATE TABLE imports (
    id             uuid PRIMARY KEY,
    user_id        uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    dest_id        uuid NOT NULL REFERENCES nodes (id) ON DELETE CASCADE,
    dest_path      text NOT NULL,
    source_dir     text NOT NULL,
    state          text NOT NULL DEFAULT 'queued'
                   CHECK (state IN ('queued', 'running', 'done', 'failed')),
    files_imported bigint NOT NULL DEFAULT 0,
    files_skipped  bigint NOT NULL DEFAULT 0,
    files_ignored  bigint NOT NULL DEFAULT 0,
    files_failed   bigint NOT NULL DEFAULT 0,
    bytes_imported bigint NOT NULL DEFAULT 0,
    last_error     text NOT NULL DEFAULT '',
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);
-- One active import per source directory and destination folder.
CREATE UNIQUE INDEX imports_active_idx ON imports (dest_id, source_dir) WHERE state IN ('queued', 'running');

-- One row per source file brought into a destination folder. A later run skips the file while its
-- size and modification time match; 'pending' marks a file whose PutFile may not have happened.
CREATE TABLE import_entries (
    dest_id     uuid NOT NULL REFERENCES nodes (id) ON DELETE CASCADE,
    source_path text NOT NULL,
    size        bigint NOT NULL,
    mtime       timestamptz NOT NULL,
    sha256      text NOT NULL,
    state       text NOT NULL CHECK (state IN ('pending', 'done')),
    -- The file this source path became: a changed source file becomes its next version, wherever
    -- the user moved or renamed it. NULL while that is not known yet, and once the file is purged.
    node_id     uuid REFERENCES nodes (id) ON DELETE SET NULL,
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (dest_id, source_path)
);
CREATE INDEX import_entries_node_idx ON import_entries (node_id) WHERE node_id IS NOT NULL;

-- +goose Down
DROP TABLE import_entries;
DROP TABLE imports;
