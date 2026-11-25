-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
CREATE TABLE ai_models (
    id                 uuid PRIMARY KEY,
    connection_id      uuid NOT NULL REFERENCES ai_connections (id) ON DELETE CASCADE,
    name               text NOT NULL,
    roles              text[] NOT NULL,
    adapters           jsonb NOT NULL DEFAULT '{}',
    profile_discovered jsonb NOT NULL DEFAULT '{}',
    profile_probed     jsonb NOT NULL DEFAULT '{}',
    profile_manual     jsonb NOT NULL DEFAULT '{}',
    listed             boolean NOT NULL DEFAULT false,
    missing_since      timestamptz,
    down_since         timestamptz,
    down_error         text NOT NULL DEFAULT '',
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    UNIQUE (connection_id, name),
    CHECK (roles <@ ARRAY['chat', 'vision', 'asr', 'embed', 'rerank']::text[] AND cardinality(roles) > 0)
);

-- +goose Down
DROP TABLE ai_models;
