-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE EXTENSION IF NOT EXISTS unaccent;

-- unaccent(regdictionary, text) is only STABLE, so an index cannot use it. This wrapper pins the
-- dictionary and its schema, which makes the result depend on nothing but the argument.
CREATE FUNCTION sfm_fold(text) RETURNS text
    LANGUAGE sql IMMUTABLE PARALLEL SAFE STRICT
    RETURN lower(public.unaccent('public.unaccent'::regdictionary, $1));

CREATE INDEX nodes_name_fold_trgm_idx ON nodes USING gin (sfm_fold(name) gin_trgm_ops);

-- +goose Down
DROP INDEX nodes_name_fold_trgm_idx;
DROP FUNCTION sfm_fold(text);
