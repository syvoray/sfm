-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
CREATE TABLE ai_roles (
    role        text PRIMARY KEY CHECK (role IN ('chat', 'vision', 'asr', 'embed', 'rerank')),
    model_id    uuid REFERENCES ai_models (id) ON DELETE RESTRICT,
    concurrency integer NOT NULL DEFAULT 2 CHECK (concurrency BETWEEN 1 AND 64),
    uses        jsonb NOT NULL DEFAULT '{}',
    updated_at  timestamptz NOT NULL DEFAULT now()
);
INSERT INTO ai_roles (role) VALUES ('chat'), ('vision'), ('asr'), ('embed'), ('rerank');

-- +goose Down
DROP TABLE ai_roles;
