-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- name: InsertAIConnection :one
INSERT INTO ai_connections (id, name, preset, base_url, credential, extra_headers, extra_header_names, locality,
                            external_confirmed, options, max_concurrency, requests_per_minute, budgets, enabled)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
RETURNING *;

-- name: UpdateAIConnection :one
UPDATE ai_connections
SET name = $2, base_url = $3, credential = $4, extra_headers = $5, extra_header_names = $6, locality = $7,
    external_confirmed = $8, options = $9, max_concurrency = $10, requests_per_minute = $11, budgets = $12,
    enabled = $13, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: GetAIConnection :one
SELECT * FROM ai_connections WHERE id = $1;

-- name: ListAIConnections :many
SELECT * FROM ai_connections ORDER BY created_at, id;

-- name: CountAIConnections :one
SELECT count(*) FROM ai_connections;

-- name: DeleteAIConnection :execrows
DELETE FROM ai_connections WHERE id = $1;

-- name: SetAIConnectionHealth :execrows
-- updated_at is the version the check saw: a check of a connection changed since then writes nothing.
UPDATE ai_connections
SET health = $2, health_error = $3, health_checked_at = now()
WHERE id = $1 AND updated_at = $4
  AND (health <> $2 OR health_error <> $3 OR health_checked_at IS NULL
       OR health_checked_at < now() - interval '1 minute');

-- name: SetAIConnectionLocality :execrows
-- updated_at is the version the caller saw: a connection changed since then keeps its locality.
UPDATE ai_connections
SET locality = $2, external_confirmed = $3, updated_at = now()
WHERE id = $1 AND updated_at = $4;

-- name: InsertAIModel :one
INSERT INTO ai_models (id, connection_id, name, roles, adapters, profile_discovered, profile_manual, listed)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: UpdateAIModel :one
UPDATE ai_models
SET roles = $2, adapters = $3, profile_manual = $4, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: SetAIModelDiscovered :exec
UPDATE ai_models SET profile_discovered = $2 WHERE id = $1;

-- name: SetAIModelProbed :exec
UPDATE ai_models SET profile_probed = $2 WHERE id = $1;

-- name: SetAIModelListed :execrows
UPDATE ai_models
SET listed = (listed OR sqlc.arg(present)::boolean),
    missing_since = CASE
        WHEN sqlc.arg(present)::boolean THEN NULL
        WHEN listed AND missing_since IS NULL THEN now()
        ELSE missing_since
    END
WHERE id = sqlc.arg(id)
  AND (sqlc.arg(present)::boolean <> (missing_since IS NULL AND listed));

-- name: SetAIModelDown :exec
UPDATE ai_models SET down_since = coalesce(down_since, now()), down_error = $2 WHERE id = $1;

-- name: ClearAIModelDown :execrows
UPDATE ai_models SET down_since = NULL, down_error = ''
WHERE id = $1 AND down_since IS NOT NULL;

-- name: GetAIModel :one
SELECT * FROM ai_models WHERE id = $1;

-- name: ListAIModels :many
SELECT * FROM ai_models ORDER BY created_at, id;

-- name: DeleteAIModel :execrows
DELETE FROM ai_models WHERE id = $1;

-- name: ListAIRoles :many
SELECT * FROM ai_roles ORDER BY role;

-- name: SetAIRole :one
UPDATE ai_roles
SET model_id = $2, concurrency = $3, uses = $4, updated_at = now()
WHERE role = $1
RETURNING *;

-- name: CountAIRolesForConnection :one
SELECT count(*) FROM ai_roles r JOIN ai_models m ON m.id = r.model_id WHERE m.connection_id = $1;

-- name: CountAIRolesForModel :one
SELECT count(*) FROM ai_roles WHERE model_id = sqlc.arg(model_id)::uuid;

-- name: InsertAIProbe :one
INSERT INTO ai_probes (id, model_id, role, outcome, latency_ms, error, details)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: LockAIModel :one
-- Serialises the writers of one model's probe layer.
SELECT id FROM ai_models WHERE id = $1 FOR UPDATE;

-- name: LatestAIProbesForModel :many
SELECT DISTINCT ON (role) *
FROM ai_probes
WHERE model_id = $1
ORDER BY role, created_at DESC, id DESC;

-- name: LatestAIProbes :many
SELECT DISTINCT ON (model_id, role) *
FROM ai_probes
ORDER BY model_id, role, created_at DESC, id DESC;

-- name: AddAIUsage :exec
INSERT INTO ai_usage (day, connection_id, model_id, role, background, requests, input_tokens,
                      output_tokens, audio_seconds, documents, estimated_cost)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
ON CONFLICT (day, connection_id, model_id, role, background) DO UPDATE
SET requests       = ai_usage.requests + EXCLUDED.requests,
    input_tokens   = ai_usage.input_tokens + EXCLUDED.input_tokens,
    output_tokens  = ai_usage.output_tokens + EXCLUDED.output_tokens,
    audio_seconds  = ai_usage.audio_seconds + EXCLUDED.audio_seconds,
    documents      = ai_usage.documents + EXCLUDED.documents,
    estimated_cost = ai_usage.estimated_cost + EXCLUDED.estimated_cost;

-- name: ListAIUsage :many
SELECT * FROM ai_usage
WHERE day BETWEEN sqlc.arg(from_day) AND sqlc.arg(to_day)
ORDER BY day DESC, connection_id, model_id, role, background;

-- name: SumAIBackgroundUsage :many
SELECT connection_id, role,
       sum(input_tokens + output_tokens)::bigint AS tokens,
       sum(audio_seconds)::double precision      AS audio_seconds,
       sum(documents)::bigint                    AS documents,
       sum(estimated_cost)::double precision     AS estimated_cost
FROM ai_usage
WHERE day = $1 AND background
GROUP BY connection_id, role;

-- name: UpsertAISetting :exec
INSERT INTO settings (key, value) VALUES ($1, $2)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now();

-- name: ClaimAISetting :execrows
INSERT INTO settings (key, value) VALUES ($1, $2) ON CONFLICT (key) DO NOTHING;
