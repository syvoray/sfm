-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
CREATE TABLE ai_connections (
    id                  uuid PRIMARY KEY,
    name                text NOT NULL,
    preset              text NOT NULL,
    base_url            text NOT NULL,
    credential          bytea,
    extra_headers       bytea,
    extra_header_names  text[] NOT NULL DEFAULT '{}',
    locality            text NOT NULL CHECK (locality IN ('local', 'external')),
    external_confirmed  boolean NOT NULL DEFAULT false,
    options             jsonb NOT NULL DEFAULT '{}',
    max_concurrency     integer NOT NULL DEFAULT 4 CHECK (max_concurrency BETWEEN 1 AND 256),
    requests_per_minute integer NOT NULL DEFAULT 0 CHECK (requests_per_minute >= 0),
    budgets             jsonb NOT NULL DEFAULT '{}',
    enabled             boolean NOT NULL DEFAULT true,
    health              text NOT NULL DEFAULT 'unknown' CHECK (health IN ('unknown', 'up', 'down')),
    health_error        text NOT NULL DEFAULT '',
    health_checked_at   timestamptz,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX ai_connections_name_key ON ai_connections (lower(name));

-- +goose Down
DROP TABLE ai_connections;
