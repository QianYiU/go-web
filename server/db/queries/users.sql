-- name: UsersCount :one
SELECT count(*) FROM users
WHERE sqlc.arg(keyword)::text = ''
    OR username LIKE '%' || sqlc.arg(keyword)::text || '%'
    OR email LIKE '%' || sqlc.arg(keyword)::text || '%'
    OR nickname LIKE '%' || sqlc.arg(keyword)::text || '%';

-- name: UsersList :many
SELECT * FROM users
WHERE sqlc.arg(keyword)::text = ''
    OR username LIKE '%' || sqlc.arg(keyword)::text || '%'
    OR email LIKE '%' || sqlc.arg(keyword)::text || '%'
    OR nickname LIKE '%' || sqlc.arg(keyword)::text || '%'
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(page_size)::integer OFFSET sqlc.arg(page_offset)::bigint;

-- name: UsersUpdate :one
UPDATE users
SET email = sqlc.arg(email), username = sqlc.arg(username), nickname = sqlc.narg(nickname),
    phone = sqlc.narg(phone), avatar = sqlc.narg(avatar), gender = sqlc.arg(gender),
    dept_id = sqlc.narg(dept_id), status = sqlc.arg(status), remark = sqlc.narg(remark),
    updated_at = statement_timestamp() AT TIME ZONE 'UTC'
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: UsersDisable :exec
UPDATE users
SET status = 0, updated_at = statement_timestamp() AT TIME ZONE 'UTC'
WHERE id = $1;
