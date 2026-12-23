-- name: NoticeCount :one
SELECT count(*) FROM notices WHERE sqlc.arg(keyword)::text = '' OR title LIKE '%' || sqlc.arg(keyword)::text || '%';

-- name: NoticeList :many
SELECT * FROM notices WHERE sqlc.arg(keyword)::text = '' OR title LIKE '%' || sqlc.arg(keyword)::text || '%'
ORDER BY created_at DESC, id DESC LIMIT sqlc.arg(page_size)::integer OFFSET sqlc.arg(page_offset)::bigint;

-- name: NoticeByID :one
SELECT * FROM notices WHERE id = $1;

-- name: NoticeCreate :one
INSERT INTO notices (id, title, content, type, status, created_by)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: NoticeUpdate :one
UPDATE notices
SET title = COALESCE(sqlc.narg(title)::varchar, title),
    content = COALESCE(sqlc.narg(content)::text, content),
    type = COALESCE(sqlc.narg(type)::integer, type),
    status = COALESCE(sqlc.narg(status)::integer, status),
    updated_at = statement_timestamp() AT TIME ZONE 'UTC'
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: NoticeDelete :one
DELETE FROM notices WHERE id = $1 RETURNING id;
