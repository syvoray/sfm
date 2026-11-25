-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- name: InsertNote :one
INSERT INTO notes (id, node_id, author_id, kind, text, audio_sha256, audio_mime, audio_size, duration_ms, transcript_status, language)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING *;

-- name: GetNote :one
SELECT * FROM notes WHERE id = $1;

-- name: LockNote :one
-- The note, locked until the transaction ends: a deletion runs its hooks on the row as it is.
SELECT * FROM notes WHERE id = $1 FOR UPDATE;

-- name: ListNotesByNode :many
SELECT * FROM notes WHERE node_id = $1 ORDER BY created_at, id;

-- name: ListNotesPage :many
-- Keyset page in chronological order; the first page passes the zero time and the nil UUID.
SELECT * FROM notes
WHERE node_id = sqlc.arg(node_id)
  AND (created_at, id) > (sqlc.arg(after_created_at)::timestamptz, sqlc.arg(after_id)::uuid)
ORDER BY created_at, id
LIMIT sqlc.arg(page_size);

-- name: UpdateNoteText :one
-- A text edit by the user. On a voice note it also marks the transcript as corrected.
UPDATE notes
SET text = $2, text_edited = (kind = 'voice'),
    transcript_status = CASE WHEN kind = 'voice' THEN 'done' ELSE '' END,
    updated_at = now()
WHERE id = $1
RETURNING *;

-- name: SetNoteTranscript :one
-- Stores a finished transcription. A transcript the user already corrected is kept.
UPDATE notes
SET text = CASE WHEN text_edited THEN text ELSE sqlc.arg(text)::text END,
    language = CASE WHEN sqlc.arg(language)::text = '' THEN language ELSE sqlc.arg(language)::text END,
    transcript_status = 'done',
    updated_at = now()
WHERE id = sqlc.arg(id) AND kind = 'voice'
RETURNING *;

-- name: SetNoteTranscriptStatus :one
UPDATE notes SET transcript_status = $2, updated_at = now()
WHERE id = $1 AND kind = 'voice'
RETURNING *;

-- name: DeleteNote :one
DELETE FROM notes WHERE id = $1 RETURNING *;

-- name: NoteAudioReferenced :one
-- The files.BlobInUse check: true while a voice note keeps the blob.
SELECT EXISTS (SELECT 1 FROM notes WHERE audio_sha256 = sqlc.arg(sha256)::text);

-- name: CountNotesByNodes :many
-- How many notes each of the nodes has, for File.notes_count; a node without notes has no row.
SELECT node_id, count(*)::int AS notes
FROM notes
WHERE node_id = ANY(sqlc.arg(node_ids)::uuid[])
GROUP BY node_id;
