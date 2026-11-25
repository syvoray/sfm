-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- name: NextIndexTargetGeneration :one
SELECT nextval('index_target_generation')::bigint AS generation;

-- name: InsertIndexTarget :exec
INSERT INTO index_targets (
    id, generation, state, fingerprint, schema_version, tokenizer_version,
    embed_model_id, embed_family, embed_dimension, embed_format_version,
    quantization, files_collection, chunks_collection, canary, cursor_seq, copy_from_id, activated_at
) VALUES (
    @id, @generation, @state, @fingerprint, @schema_version, @tokenizer_version,
    @embed_model_id, @embed_family, @embed_dimension, @embed_format_version,
    @quantization, @files_collection, @chunks_collection, @canary, @cursor_seq, @copy_from_id,
    CASE WHEN @state::text = 'active' THEN now() END
);

-- The table holds a handful of rows; every reader lists it. The canary is read on its own.
-- name: ListIndexTargets :many
SELECT id, generation, state, fingerprint, schema_version, tokenizer_version,
       embed_model_id, embed_family, embed_dimension, embed_format_version,
       quantization, files_collection, chunks_collection, dense_blocked, cursor_seq,
       copy_from_id, fill_after, filled, verify_after, points_total, points_dense,
       created_at, coalesce(activated_at, created_at)::timestamptz AS activated_at
FROM index_targets
ORDER BY generation;

-- name: GetIndexTargetCanary :one
SELECT canary FROM index_targets WHERE id = @id;

-- name: SetIndexTargetCanary :exec
UPDATE index_targets SET canary = @canary, canary_checked_at = now(), updated_at = now() WHERE id = @id;

-- name: SetIndexTargetModelCheck :exec
UPDATE index_targets
SET embed_model_id = @embed_model_id, dense_blocked = @dense_blocked, canary_checked_at = now(), updated_at = now()
WHERE id = @id;

-- name: AdvanceIndexTargetCursor :exec
UPDATE index_targets SET cursor_seq = @cursor_seq, updated_at = now()
WHERE id = @id AND cursor_seq < @cursor_seq;

-- name: SetIndexTargetFill :exec
UPDATE index_targets SET fill_after = @fill_after, filled = @filled, updated_at = now() WHERE id = @id;

-- name: SetIndexTargetVerifyAfter :exec
UPDATE index_targets SET verify_after = @verify_after WHERE id = @id;

-- name: RefreshIndexTargetStats :one
UPDATE index_targets t
SET points_total = s.total, points_dense = s.dense, updated_at = now()
FROM (
    SELECT count(*) AS total, count(*) FILTER (WHERE p.dense_state = 'done') AS dense
    FROM index_points p WHERE p.target_id = @id
) s
WHERE t.id = @id
RETURNING t.points_total, t.points_dense;

-- name: SetIndexTargetState :exec
UPDATE index_targets
SET state = @state,
    activated_at = CASE WHEN @state::text = 'active' THEN now() ELSE activated_at END,
    retired_at = CASE WHEN @state::text = 'retiring' THEN now() ELSE retired_at END,
    updated_at = now()
WHERE id = @id;

-- name: DeleteIndexTarget :exec
DELETE FROM index_targets WHERE id = @id;

-- name: LockIndexTarget :exec
SELECT pg_advisory_xact_lock(@key::bigint);

-- name: ListIndexPointsForNode :many
SELECT point_id, kind, content_hash, dense_hash, applied_seq
FROM index_points
WHERE target_id = @target_id AND node_id = @node_id;

-- name: InsertIndexPoints :exec
INSERT INTO index_points (target_id, point_id, node_id, kind, content_hash, dense_hash, tokens_est, priority, applied_seq)
SELECT @target_id::uuid, unnest(@point_ids::uuid[]), @node_id::uuid, unnest(@kinds::text[]),
       unnest(@content_hashes::text[]), unnest(@dense_hashes::text[]), unnest(@tokens::integer[]),
       @priority::smallint, @applied_seq::bigint
ON CONFLICT (target_id, point_id) DO UPDATE
SET node_id = EXCLUDED.node_id, kind = EXCLUDED.kind, content_hash = EXCLUDED.content_hash,
    dense_hash = EXCLUDED.dense_hash, tokens_est = EXCLUDED.tokens_est, priority = EXCLUDED.priority,
    applied_seq = EXCLUDED.applied_seq, card_stale = false, updated_at = now();

-- The text of an existing point changed. Its dense vector, if any, stays until the backfill replaces it.
-- name: UpdateIndexPointContent :exec
UPDATE index_points
SET content_hash = @content_hash, tokens_est = @tokens_est, priority = @priority, applied_seq = @applied_seq,
    card_stale = false, updated_at = now()
WHERE target_id = @target_id AND point_id = @point_id;

-- name: SetIndexPointsSeq :exec
UPDATE index_points SET applied_seq = @applied_seq
WHERE target_id = @target_id AND node_id = ANY(@node_ids::uuid[]) AND applied_seq < @applied_seq;

-- name: DeleteIndexPoints :exec
DELETE FROM index_points WHERE target_id = @target_id AND point_id = ANY(@point_ids::uuid[]);

-- name: DeleteIndexPointsForNode :exec
DELETE FROM index_points WHERE target_id = @target_id AND node_id = @node_id;

-- name: ListDenseWork :many
SELECT point_id, node_id, kind, content_hash
FROM index_points
WHERE target_id = @target_id AND dense_hash <> content_hash
ORDER BY priority DESC, updated_at, point_id
LIMIT @max_rows;

-- Only points whose text is still the one that was embedded are marked.
-- name: MarkDenseDone :many
UPDATE index_points p
SET dense_hash = p.content_hash, updated_at = now()
FROM (SELECT unnest(@point_ids::uuid[]) AS point_id, unnest(@content_hashes::text[]) AS content_hash) u
WHERE p.target_id = @target_id AND p.point_id = u.point_id AND p.content_hash = u.content_hash
RETURNING p.point_id;

-- Rows the backfill cannot embed now go behind every other row of dense work, unless their text
-- changed since it listed them.
-- name: DeferDenseWork :exec
UPDATE index_points p
SET priority = @priority::smallint, updated_at = now()
FROM (SELECT unnest(@point_ids::uuid[]) AS point_id, unnest(@content_hashes::text[]) AS content_hash) u
WHERE p.target_id = @target_id AND p.point_id = u.point_id AND p.content_hash = u.content_hash;

-- name: ResetDense :exec
UPDATE index_points SET dense_hash = '', updated_at = now()
WHERE target_id = @target_id AND point_id = ANY(@point_ids::uuid[]);

-- name: MarkCardsStale :exec
UPDATE index_points SET card_stale = true
WHERE target_id = @target_id AND kind = 'card' AND node_id = ANY(@node_ids::uuid[]);

-- name: ClearCardStale :exec
UPDATE index_points SET card_stale = false
WHERE target_id = @target_id AND node_id = @node_id AND card_stale;

-- name: ListStaleCards :many
SELECT node_id FROM index_points
WHERE target_id = @target_id AND card_stale
ORDER BY node_id
LIMIT @max_rows;

-- name: CountIndexPoints :one
SELECT count(*) AS total,
       count(*) FILTER (WHERE dense_state = 'done') AS dense,
       count(*) FILTER (WHERE dense_hash <> content_hash) AS dense_work,
       count(*) FILTER (WHERE card_stale) AS stale_cards,
       count(*) FILTER (WHERE kind = 'card') AS cards,
       coalesce(sum(tokens_est), 0)::bigint AS tokens
FROM index_points
WHERE target_id = @target_id;

-- The work the backfill can do on a target: dense work that is not deferred, and stale cards.
-- Both counts use a partial index, so their cost follows the work, not the size of the target.
-- name: CountIndexWork :one
SELECT
    (SELECT count(*) FROM index_points d
     WHERE d.target_id = @target_id AND d.dense_hash <> d.content_hash AND d.priority > @deferred::smallint) AS dense_work,
    (SELECT count(*) FROM index_points s WHERE s.target_id = @target_id AND s.card_stale) AS stale_cards;

-- name: ListIndexPointsForNodes :many
SELECT point_id, node_id, kind, dense_state, applied_seq
FROM index_points
WHERE target_id = @target_id AND node_id = ANY(@node_ids::uuid[]);

-- name: ListCardNodesAfter :many
SELECT node_id FROM index_points
WHERE target_id = @target_id AND kind = 'card' AND node_id > @after
ORDER BY node_id
LIMIT @max_rows;

-- name: DeleteIndexPointsBatch :execrows
DELETE FROM index_points d
USING (SELECT p.point_id FROM index_points p WHERE p.target_id = @target_id LIMIT @max_rows) s
WHERE d.target_id = @target_id AND d.point_id = s.point_id;

-- name: PutReindexRequest :exec
INSERT INTO settings (key, value) VALUES ('index.reindex_request', @value)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now();

-- name: TakeReindexRequest :many
DELETE FROM settings WHERE key = 'index.reindex_request' RETURNING value;
