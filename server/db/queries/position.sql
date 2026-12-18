-- name: PositionList :many
SELECT * FROM positions ORDER BY id;

-- name: PositionByID :one
SELECT * FROM positions WHERE id = $1;

-- name: PositionCreate :one
INSERT INTO positions (id, name, code, "order", status, "desc")
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: PositionUpdate :one
UPDATE positions
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    code = COALESCE(sqlc.narg(code)::varchar, code),
    "order" = COALESCE(sqlc.narg(sort_order)::integer, "order"),
    status = COALESCE(sqlc.narg(status)::integer, status),
    "desc" = COALESCE(sqlc.narg(description)::text, "desc"),
    updated_at = statement_timestamp() AT TIME ZONE 'UTC'
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: PositionDelete :one
DELETE FROM positions WHERE id = $1 RETURNING id;
