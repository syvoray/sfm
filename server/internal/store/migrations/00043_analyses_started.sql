-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
-- When the analysis run whose result is stored began, by the database clock. Two runs of one file
-- can overlap (a note arrives while one runs, or a new version is analysed while the old one waits
-- for the model): a run that began earlier never overwrites the result of one that began later.
-- NULL for rows a run never wrote (a correction made before any analysis).
ALTER TABLE analyses ADD COLUMN analyzed_from timestamptz;

-- +goose Down
ALTER TABLE analyses DROP COLUMN analyzed_from;
