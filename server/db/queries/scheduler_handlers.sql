-- name: SchedulerSessionRetentionPreview :one
WITH eligible_sessions AS (
    SELECT id FROM auth_sessions
    WHERE COALESCE(revoked_at, expires_at) <
        (now() AT TIME ZONE 'UTC') - sqlc.arg(retention_days)::int * interval '1 day'
)
SELECT
    (SELECT count(*) FROM eligible_sessions) AS sessions,
    (SELECT count(*) FROM refresh_tokens AS t JOIN eligible_sessions AS s ON s.id = t.session_id) AS tokens;

-- name: SchedulerSessionRetentionDeleteTokens :execrows
WITH candidates AS (
    SELECT t.id
    FROM refresh_tokens AS t
    JOIN auth_sessions AS s ON s.id = t.session_id
    WHERE COALESCE(s.revoked_at, s.expires_at) <
        (now() AT TIME ZONE 'UTC') - sqlc.arg(retention_days)::int * interval '1 day'
    ORDER BY s.id, t.id
    LIMIT sqlc.arg(batch_size)::int
    FOR UPDATE OF t SKIP LOCKED
)
DELETE FROM refresh_tokens AS t USING candidates AS c WHERE t.id = c.id;

-- name: SchedulerSessionRetentionDeleteSessions :execrows
WITH candidates AS (
    SELECT s.id
    FROM auth_sessions AS s
    WHERE COALESCE(s.revoked_at, s.expires_at) <
        (now() AT TIME ZONE 'UTC') - sqlc.arg(retention_days)::int * interval '1 day'
        AND NOT EXISTS (SELECT 1 FROM refresh_tokens AS t WHERE t.session_id = s.id)
    ORDER BY s.id
    LIMIT sqlc.arg(batch_size)::int
    FOR UPDATE OF s SKIP LOCKED
)
DELETE FROM auth_sessions AS s USING candidates AS c WHERE s.id = c.id;
