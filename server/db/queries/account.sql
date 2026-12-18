-- name: AccountRegistrationEnabled :one
SELECT (type = 'boolean' AND value = 'true')::boolean AS enabled
FROM sys_configs WHERE key = 'sys.account.registerEnabled';

-- name: AccountLockRegistration :one
SELECT (type = 'boolean' AND value = 'true')::boolean AS enabled
FROM sys_configs WHERE key = 'sys.account.registerEnabled' FOR UPDATE;

-- name: AccountByID :one
SELECT * FROM users WHERE id = $1;

-- name: AccountByEmail :one
SELECT * FROM users WHERE lower(btrim(email)) = sqlc.arg(email)::text;

-- name: AccountByUsername :one
SELECT * FROM users WHERE username = $1;

-- name: AccountConflicts :one
SELECT EXISTS(SELECT 1 FROM users u WHERE lower(btrim(u.email)) = sqlc.arg(email)::text) AS email_taken,
       EXISTS(SELECT 1 FROM users v WHERE v.username = sqlc.arg(username)) AS username_taken;

-- name: AccountInsert :one
INSERT INTO users(id, email, username, password_hash, status)
VALUES ($1,$2,$3,$4,1) RETURNING *;

-- name: AccountReplacePassword :execrows
UPDATE users SET password_hash = sqlc.arg(new_hash), updated_at = statement_timestamp() AT TIME ZONE 'UTC'
WHERE id = sqlc.arg(id) AND password_hash = sqlc.arg(expected_hash) AND status = 1;

-- name: AccountRevokeSessions :exec
UPDATE auth_sessions SET revoked_at = statement_timestamp() AT TIME ZONE 'UTC', revoked_reason = sqlc.arg(reason)::varchar
WHERE user_id = sqlc.arg(user_id) AND revoked_at IS NULL;

-- name: AccountUpdateProfile :one
UPDATE users SET email = sqlc.arg(email), username = sqlc.arg(username),
    nickname = sqlc.narg(nickname), phone = sqlc.narg(phone), avatar = sqlc.narg(avatar),
    gender = sqlc.arg(gender), updated_at = statement_timestamp() AT TIME ZONE 'UTC'
WHERE id = sqlc.arg(id) RETURNING *;

-- name: AccountResetPassword :execrows
UPDATE users SET password_hash = $2, updated_at = statement_timestamp() AT TIME ZONE 'UTC'
WHERE id = $1;
