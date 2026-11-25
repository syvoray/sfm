-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- Names that contain the text, accents and case ignored; names that start with it come first.
-- pattern is the text as typed: \, % and _ are made literal after folding it, since folding turns
-- some characters into them (the fullwidth ％ ＿ ＼).
-- name: SuggestFilesBySubstring :many
WITH q AS (
  SELECT replace(replace(replace(sfm_fold(sqlc.arg(pattern)::text), '\', '\\'), '%', '\%'), '_', '\_') AS literal
)
SELECT n.id
FROM nodes n, q
WHERE n.space_id = ANY(sqlc.arg(space_ids)::uuid[])
  AND n.kind = 'file'
  AND n.trashed_at IS NULL
  AND sfm_fold(n.name) LIKE '%' || q.literal || '%'
ORDER BY (sfm_fold(n.name) LIKE q.literal || '%') DESC, length(n.name), n.name
LIMIT sqlc.arg(max_rows);

-- The closest names by trigram word similarity (pg_trgm.word_similarity_threshold, 0.6 by default).
-- name: SuggestFilesBySimilarity :many
SELECT n.id
FROM nodes n
WHERE n.space_id = ANY(sqlc.arg(space_ids)::uuid[])
  AND n.kind = 'file'
  AND n.trashed_at IS NULL
  AND sfm_fold(sqlc.arg(query)::text) <% sfm_fold(n.name)
ORDER BY word_similarity(sfm_fold(sqlc.arg(query)::text), sfm_fold(n.name)) DESC, length(n.name), n.name
LIMIT sqlc.arg(max_rows);
