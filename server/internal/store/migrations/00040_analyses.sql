-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
-- One row per file: the analysis of the version named in version_id (only the current version is
-- analysed). Fields listed in user_fields were corrected by hand and no later analysis overwrites them.
-- version_id has no foreign key on purpose: pruning old versions must never drop a user's corrections.
CREATE TABLE analyses (
    node_id          uuid PRIMARY KEY REFERENCES nodes(id) ON DELETE CASCADE,
    version_id       uuid NOT NULL,
    title            text NOT NULL DEFAULT '',
    summary          text NOT NULL DEFAULT '',
    category         text NOT NULL DEFAULT '',
    doc_type         text NOT NULL DEFAULT '',
    language         text NOT NULL DEFAULT '',
    entities         jsonb NOT NULL DEFAULT '{}',
    key_dates        jsonb NOT NULL DEFAULT '[]',
    amounts          jsonb NOT NULL DEFAULT '[]',
    sensitivity      text NOT NULL DEFAULT 'none'
        CHECK (sensitivity IN ('none', 'personal', 'financial', 'health', 'credentials')),
    suggested_name   text NOT NULL DEFAULT '',
    confidence       double precision NOT NULL DEFAULT 0 CHECK (confidence >= 0 AND confidence <= 1),
    model            text NOT NULL DEFAULT '',
    pipeline_version integer NOT NULL DEFAULT 0,
    user_fields      text[] NOT NULL DEFAULT '{}',
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX analyses_category_idx ON analyses (category);

-- +goose Down
DROP TABLE analyses;
