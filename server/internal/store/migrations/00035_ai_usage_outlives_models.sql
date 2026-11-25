-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
-- Usage outlives the model it was metered for: deleting a model must not erase the cost history,
-- nor today's background usage of its connection, which the connection's budget counts.
ALTER TABLE ai_usage DROP CONSTRAINT ai_usage_model_id_fkey;

-- +goose Down
DELETE FROM ai_usage u WHERE NOT EXISTS (SELECT 1 FROM ai_models m WHERE m.id = u.model_id);
ALTER TABLE ai_usage ADD CONSTRAINT ai_usage_model_id_fkey
    FOREIGN KEY (model_id) REFERENCES ai_models (id) ON DELETE CASCADE;
