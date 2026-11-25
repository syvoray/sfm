-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- name: LockAccounts :exec
-- Serialises first-admin creation and every change that could leave the server without an
-- active admin. Released when the transaction ends.
SELECT pg_advisory_xact_lock(7310001);

-- name: CountUsers :one
SELECT count(*) FROM users;

-- name: CountActiveAdmins :one
SELECT count(*) FROM users WHERE role = 'admin' AND disabled_at IS NULL;

-- name: CreateUser :one
INSERT INTO users (id, email, name, password_hash, role, locale)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetUser :one
SELECT * FROM users WHERE id = $1;

-- name: GetUserForUpdate :one
SELECT * FROM users WHERE id = $1 FOR UPDATE;

-- name: GetUserByEmail :one
SELECT * FROM users WHERE email = $1;

-- name: ListUsers :many
SELECT * FROM users
WHERE id > sqlc.arg(after_id)
ORDER BY id
LIMIT sqlc.arg(page_limit);

-- name: UpdateUser :one
UPDATE users SET
    name          = COALESCE(sqlc.narg(name), name),
    role          = COALESCE(sqlc.narg(role), role),
    locale        = COALESCE(sqlc.narg(locale), locale),
    password_hash = COALESCE(sqlc.narg(password_hash), password_hash),
    disabled_at   = CASE
                        WHEN sqlc.narg(disabled)::boolean IS NULL THEN disabled_at
                        WHEN sqlc.narg(disabled)::boolean THEN COALESCE(disabled_at, now())
                        ELSE NULL
                    END,
    updated_at    = now()
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: CreateSession :one
INSERT INTO sessions (id, user_id, device_name, platform, rotated_at, expires_at, created_at)
VALUES (sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(device_name), sqlc.arg(platform), sqlc.arg(now), sqlc.arg(expires_at), sqlc.arg(now))
RETURNING *;

-- name: GetSession :one
SELECT * FROM sessions WHERE id = $1;

-- name: GetSessionForUpdate :one
SELECT * FROM sessions WHERE id = $1 FOR UPDATE;

-- name: GetSessionPrincipal :one
-- The live session behind an access token, with the user's current role.
SELECT s.id AS session_id, u.id AS user_id, u.role
FROM sessions s
JOIN users u ON u.id = s.user_id
WHERE s.id = sqlc.arg(id) AND s.revoked_at IS NULL AND s.expires_at > sqlc.arg(now) AND u.disabled_at IS NULL;

-- name: RotateSession :exec
UPDATE sessions
SET refresh_generation = refresh_generation + 1, rotated_at = sqlc.arg(now), expires_at = sqlc.arg(expires_at), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);

-- name: RevokeSession :execrows
UPDATE sessions SET revoked_at = now(), revoked_reason = sqlc.arg(reason), updated_at = now()
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id) AND revoked_at IS NULL;

-- name: RevokeUserSessions :execrows
UPDATE sessions SET revoked_at = now(), revoked_reason = sqlc.arg(reason), updated_at = now()
WHERE user_id = sqlc.arg(user_id) AND revoked_at IS NULL AND id <> sqlc.arg(except_id);

-- name: ListSessions :many
SELECT * FROM sessions
WHERE user_id = sqlc.arg(user_id) AND revoked_at IS NULL AND expires_at > sqlc.arg(now)
ORDER BY rotated_at DESC, id;
