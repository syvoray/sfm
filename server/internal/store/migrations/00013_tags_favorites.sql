-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
CREATE TABLE tags (
    id              uuid PRIMARY KEY,
    space_id        uuid NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    name            text NOT NULL,
    normalized_name text NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (space_id, normalized_name)
);

CREATE TABLE node_tags (
    node_id    uuid NOT NULL REFERENCES nodes (id) ON DELETE CASCADE,
    tag_id     uuid NOT NULL REFERENCES tags (id) ON DELETE CASCADE,
    source     text NOT NULL CHECK (source IN ('user', 'ai')),
    -- An AI tag the user removed. The row stays so that re-analysis does not apply it again.
    rejected   boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (node_id, tag_id),
    CHECK (NOT rejected OR source = 'ai')
);
CREATE INDEX node_tags_tag_id_idx ON node_tags (tag_id);

CREATE TABLE favorites (
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    node_id    uuid NOT NULL REFERENCES nodes (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, node_id)
);
CREATE INDEX favorites_node_id_idx ON favorites (node_id);

-- +goose Down
DROP TABLE favorites;
DROP TABLE node_tags;
DROP TABLE tags;
