-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- name: GetSetting :one
SELECT value FROM settings WHERE key = $1;

-- name: InsertSettingIfAbsent :exec
INSERT INTO settings (key, value) VALUES ($1, $2) ON CONFLICT (key) DO NOTHING;
