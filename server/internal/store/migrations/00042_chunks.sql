-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
-- Searchable passages. The id is also the id of the point in the search index, and it is derived
-- from the passage itself (see pipeline.Chunks), so the same passage keeps its id. A chunk belongs
-- either to a file version (content, transcript, visual) or to a note.
CREATE TABLE chunks (
    id         uuid PRIMARY KEY,
    node_id    uuid NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    version_id uuid REFERENCES file_versions(id) ON DELETE CASCADE,
    note_id    uuid REFERENCES notes(id) ON DELETE CASCADE,
    kind       text NOT NULL CHECK (kind IN ('content', 'transcript', 'visual', 'note')),
    ordinal    integer NOT NULL CHECK (ordinal >= 0),
    heading    text NOT NULL DEFAULT '',
    text       text NOT NULL,
    locator    jsonb NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((kind = 'note') = (note_id IS NOT NULL)),
    CHECK ((kind = 'note') = (version_id IS NULL))
);
CREATE INDEX chunks_node_idx ON chunks (node_id, kind, ordinal);
CREATE INDEX chunks_note_idx ON chunks (note_id) WHERE note_id IS NOT NULL;

-- +goose Down
DROP TABLE chunks;
