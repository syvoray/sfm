-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
CREATE TABLE ai_probes (
    id         uuid PRIMARY KEY,
    model_id   uuid NOT NULL REFERENCES ai_models (id) ON DELETE CASCADE,
    role       text NOT NULL CHECK (role IN ('chat', 'vision', 'asr', 'embed', 'rerank')),
    outcome    text NOT NULL CHECK (outcome IN ('passed', 'failed', 'error')),
    latency_ms integer NOT NULL,
    error      text NOT NULL DEFAULT '',
    details    jsonb NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ai_probes_model_role_idx ON ai_probes (model_id, role, created_at DESC);

-- +goose Down
DROP TABLE ai_probes;
