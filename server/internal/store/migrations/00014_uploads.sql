-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
-- One row per tus upload. The upload URL is the credential: token_hash is the SHA-256 (hex) of
-- the random id in that URL, so the table alone cannot be used to resume somebody's upload.
CREATE TABLE uploads (
    id           uuid PRIMARY KEY,
    token_hash   text NOT NULL UNIQUE,
    user_id      uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    parent_id    uuid NOT NULL,
    name         text NOT NULL,
    mime         text NOT NULL DEFAULT '',
    client_mtime timestamptz,
    on_conflict  text NOT NULL CHECK (on_conflict IN ('version', 'rename', 'fail')),
    device       text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL,
    -- Set together when the finished upload became a file version.
    completed_at timestamptz,
    node_id      uuid,
    version_id   uuid,
    size         bigint,
    CHECK ((completed_at IS NULL) = (node_id IS NULL)),
    CHECK ((completed_at IS NULL) = (version_id IS NULL)),
    CHECK ((completed_at IS NULL) = (size IS NULL))
);
CREATE INDEX uploads_expires_at_idx ON uploads (expires_at);

-- +goose Down
DROP TABLE uploads;
