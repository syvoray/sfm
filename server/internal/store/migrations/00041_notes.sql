-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
CREATE TABLE notes (
    id                uuid PRIMARY KEY,
    node_id           uuid NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    author_id         uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind              text NOT NULL CHECK (kind IN ('text', 'voice')),
    -- The note, or the transcript of a voice note. text_edited marks a transcript the user
    -- corrected: a transcription that finishes later must not replace it.
    text              text NOT NULL DEFAULT '',
    text_edited       boolean NOT NULL DEFAULT false,
    audio_sha256      text,
    audio_mime        text NOT NULL DEFAULT '',
    audio_size        bigint NOT NULL DEFAULT 0,
    duration_ms       bigint CHECK (duration_ms IS NULL OR duration_ms >= 0),
    transcript_status text NOT NULL DEFAULT ''
        CHECK (transcript_status IN ('', 'pending', 'done', 'failed', 'no_model')),
    -- The client's language hint at creation, then the language the transcription detected.
    language          text NOT NULL DEFAULT '',
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    CHECK ((kind = 'voice') = (audio_sha256 IS NOT NULL)),
    CHECK ((kind = 'voice') = (transcript_status <> ''))
);
CREATE INDEX notes_node_idx ON notes (node_id, created_at, id);
CREATE INDEX notes_audio_idx ON notes (audio_sha256) WHERE audio_sha256 IS NOT NULL;

-- +goose Down
DROP TABLE notes;
