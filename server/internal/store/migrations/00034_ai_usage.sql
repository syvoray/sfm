-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
CREATE TABLE ai_usage (
    day            date NOT NULL,
    connection_id  uuid NOT NULL REFERENCES ai_connections (id) ON DELETE CASCADE,
    model_id       uuid NOT NULL REFERENCES ai_models (id) ON DELETE CASCADE,
    role           text NOT NULL CHECK (role IN ('chat', 'vision', 'asr', 'embed', 'rerank')),
    background     boolean NOT NULL,
    requests       bigint NOT NULL DEFAULT 0,
    input_tokens   bigint NOT NULL DEFAULT 0,
    output_tokens  bigint NOT NULL DEFAULT 0,
    audio_seconds  double precision NOT NULL DEFAULT 0,
    documents      bigint NOT NULL DEFAULT 0,
    estimated_cost double precision NOT NULL DEFAULT 0,
    PRIMARY KEY (day, connection_id, model_id, role, background)
);

-- +goose Down
DROP TABLE ai_usage;
