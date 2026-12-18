-- name: AuthCreateSession :exec
INSERT INTO auth_sessions (id, user_id, expires_at, expiration_mode, is_persistent, ip, user_agent)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: AuthCreateRefresh :exec
INSERT INTO refresh_tokens (id, user_id, session_id, token_hash, expiration_mode, expires_at, is_persistent)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: AuthLoginInfo :exec
UPDATE users SET last_login_at = statement_timestamp() AT TIME ZONE 'UTC',
    last_login_ip = sqlc.arg(ip), updated_at = statement_timestamp() AT TIME ZONE 'UTC',
    password_hash = COALESCE(NULLIF(sqlc.arg(upgrade_hash)::text, ''), password_hash)
WHERE id = sqlc.arg(id);

-- name: AuthRefreshOwner :one
SELECT user_id, session_id FROM refresh_tokens WHERE token_hash = $1;

-- name: AuthRefreshState :one
-- The caller has already locked the account and session, in that order.
-- Read the token again after waiting so a concurrent rotation is observable.
SELECT t.id AS token_id, (t.used_at IS NOT NULL)::boolean AS used,
    (u.status <> 1 OR t.revoked_at IS NOT NULL OR t.expires_at <= (statement_timestamp() AT TIME ZONE 'UTC'))::boolean AS invalid,
    u.username, s.expires_at, s.expiration_mode, s.is_persistent
FROM refresh_tokens t
JOIN auth_sessions s ON s.id = t.session_id AND s.user_id = t.user_id
JOIN users u ON u.id = s.user_id
WHERE t.token_hash = $1 AND s.id = $2 AND s.user_id = $3
  AND s.revoked_at IS NULL AND s.expires_at > (statement_timestamp() AT TIME ZONE 'UTC')
FOR UPDATE OF t;

-- name: AuthConsumeRefresh :exec
UPDATE refresh_tokens SET used_at = statement_timestamp() AT TIME ZONE 'UTC' WHERE id = $1;

-- name: AuthSetExpiry :exec
UPDATE auth_sessions SET expires_at = $2 WHERE id = $1;

-- name: AuthRevokeSession :execrows
UPDATE auth_sessions SET revoked_at = statement_timestamp() AT TIME ZONE 'UTC',
    revoked_reason = sqlc.arg(reason)::varchar
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id) AND revoked_at IS NULL;
