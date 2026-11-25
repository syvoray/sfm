-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- name: GetAnalysis :one
SELECT * FROM analyses WHERE node_id = $1;

-- name: ListAnalysesByNodes :many
SELECT * FROM analyses WHERE node_id = ANY(sqlc.arg(node_ids)::uuid[]);

-- name: SaveModelAnalysis :one
-- Writes what the model produced. A field named in user_fields keeps its stored value. A result
-- from a run that began before the stored one's (analyzed_from) is not written: no row returns.
INSERT INTO analyses (
    node_id, version_id, title, summary, category, doc_type, language, entities, key_dates,
    amounts, sensitivity, suggested_name, confidence, model, pipeline_version, analyzed_from
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16
)
ON CONFLICT (node_id) DO UPDATE SET
    version_id       = EXCLUDED.version_id,
    title            = CASE WHEN 'title' = ANY(analyses.user_fields) THEN analyses.title ELSE EXCLUDED.title END,
    summary          = CASE WHEN 'summary' = ANY(analyses.user_fields) THEN analyses.summary ELSE EXCLUDED.summary END,
    category         = CASE WHEN 'category' = ANY(analyses.user_fields) THEN analyses.category ELSE EXCLUDED.category END,
    doc_type         = CASE WHEN 'doc_type' = ANY(analyses.user_fields) THEN analyses.doc_type ELSE EXCLUDED.doc_type END,
    suggested_name   = CASE WHEN 'suggested_name' = ANY(analyses.user_fields) THEN analyses.suggested_name ELSE EXCLUDED.suggested_name END,
    language         = EXCLUDED.language,
    entities         = EXCLUDED.entities,
    key_dates        = EXCLUDED.key_dates,
    amounts          = EXCLUDED.amounts,
    sensitivity      = EXCLUDED.sensitivity,
    confidence       = EXCLUDED.confidence,
    model            = EXCLUDED.model,
    pipeline_version = EXCLUDED.pipeline_version,
    analyzed_from    = coalesce(EXCLUDED.analyzed_from, analyses.analyzed_from),
    updated_at       = now()
WHERE analyses.analyzed_from IS NULL OR EXCLUDED.analyzed_from IS NULL
   OR analyses.analyzed_from <= EXCLUDED.analyzed_from
RETURNING *;

-- name: CorrectAnalysis :one
-- Applies a correction made by hand. A NULL argument leaves its field alone; a non-NULL one sets
-- the field, and the field's name is added to user_fields.
INSERT INTO analyses (node_id, version_id, title, summary, category, doc_type, suggested_name, user_fields)
VALUES (
    sqlc.arg(node_id), sqlc.arg(version_id),
    coalesce(sqlc.narg(title)::text, ''), coalesce(sqlc.narg(summary)::text, ''),
    coalesce(sqlc.narg(category)::text, ''), coalesce(sqlc.narg(doc_type)::text, ''),
    coalesce(sqlc.narg(suggested_name)::text, ''), sqlc.arg(fields)::text[]
)
ON CONFLICT (node_id) DO UPDATE SET
    title          = coalesce(sqlc.narg(title)::text, analyses.title),
    summary        = coalesce(sqlc.narg(summary)::text, analyses.summary),
    category       = coalesce(sqlc.narg(category)::text, analyses.category),
    doc_type       = coalesce(sqlc.narg(doc_type)::text, analyses.doc_type),
    suggested_name = coalesce(sqlc.narg(suggested_name)::text, analyses.suggested_name),
    user_fields    = ARRAY(SELECT DISTINCT f FROM unnest(analyses.user_fields || sqlc.arg(fields)::text[]) AS f ORDER BY f),
    updated_at     = now()
RETURNING *;

-- name: UpsertTaxonomy :exec
INSERT INTO settings (key, value) VALUES ('taxonomy', $1)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now();
