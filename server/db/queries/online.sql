-- name: OnlineCount :one
SELECT count(*) FROM auth_sessions s JOIN users u ON u.id = s.user_id
WHERE s.revoked_at IS NULL AND s.expires_at > (transaction_timestamp() AT TIME ZONE 'UTC')
    AND u.status = 1;

-- name: OnlineList :many
SELECT s.id, s.user_id, u.username, u.email, s.ip, s.created_at
FROM auth_sessions s JOIN users u ON u.id = s.user_id
WHERE s.revoked_at IS NULL AND s.expires_at > (transaction_timestamp() AT TIME ZONE 'UTC')
    AND u.status = 1
ORDER BY s.created_at DESC, s.id DESC
LIMIT sqlc.arg(page_size)::integer OFFSET sqlc.arg(page_offset)::bigint;

-- name: OnlineSessionOwner :one
SELECT user_id FROM auth_sessions WHERE id = $1;
