-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
CREATE SEQUENCE index_target_generation;

-- One row per pair of physical Qdrant collections (spec §12.4). uuid.Nil stands for "none" in
-- embed_model_id, copy_from_id, fill_after and verify_after, so that no column the Go code reads
-- is nullable.
CREATE TABLE index_targets (
    id                   uuid PRIMARY KEY,
    generation           bigint NOT NULL UNIQUE,
    state                text NOT NULL CHECK (state IN ('building', 'active', 'retiring')),
    fingerprint          text NOT NULL,
    schema_version       integer NOT NULL,
    tokenizer_version    integer NOT NULL,
    embed_model_id       uuid NOT NULL,
    embed_family         text NOT NULL,
    embed_dimension      integer NOT NULL,
    embed_format_version text NOT NULL,
    quantization         text NOT NULL CHECK (quantization IN ('scalar', 'binary', 'none')),
    files_collection     text NOT NULL UNIQUE,
    chunks_collection    text NOT NULL UNIQUE,
    canary               jsonb NOT NULL DEFAULT '[]',
    canary_checked_at    timestamptz,
    dense_blocked        boolean NOT NULL DEFAULT false,
    cursor_seq           bigint NOT NULL DEFAULT 0,
    copy_from_id         uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
    fill_after           uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
    filled               boolean NOT NULL DEFAULT false,
    verify_after         uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
    points_total         bigint NOT NULL DEFAULT 0,
    points_dense         bigint NOT NULL DEFAULT 0,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    activated_at         timestamptz,
    retired_at           timestamptz
);

CREATE UNIQUE INDEX index_targets_one_active ON index_targets (state) WHERE state = 'active';
CREATE UNIQUE INDEX index_targets_one_building ON index_targets (state) WHERE state = 'building';

-- One row per target and chunk point. The card row also stands for the file point of its node.
-- dense_hash is the content_hash the stored dense vector was computed from ('' = none), so
-- dense_hash <> content_hash means "needs a dense vector".
CREATE TABLE index_points (
    target_id    uuid NOT NULL REFERENCES index_targets (id) ON DELETE CASCADE,
    point_id     uuid NOT NULL,
    node_id      uuid NOT NULL,
    kind         text NOT NULL CHECK (kind IN ('card', 'content', 'transcript', 'visual', 'note')),
    content_hash text NOT NULL,
    dense_hash   text NOT NULL DEFAULT '',
    dense_state  text NOT NULL GENERATED ALWAYS AS (CASE WHEN dense_hash = '' THEN 'pending' ELSE 'done' END) STORED,
    tokens_est   integer NOT NULL,
    priority     smallint NOT NULL,
    applied_seq  bigint NOT NULL,
    card_stale   boolean NOT NULL DEFAULT false,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (target_id, point_id)
);

CREATE INDEX index_points_node ON index_points (target_id, node_id);
CREATE INDEX index_points_dense_work ON index_points (target_id, priority DESC, updated_at)
    WHERE dense_hash <> content_hash;
CREATE INDEX index_points_card_stale ON index_points (target_id, node_id) WHERE card_stale;

-- +goose Down
DROP TABLE index_points;
DROP TABLE index_targets;
DROP SEQUENCE index_target_generation;
