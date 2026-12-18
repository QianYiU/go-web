-- name: PermissionList :many
SELECT * FROM permissions ORDER BY id;

-- name: PermissionByID :one
SELECT * FROM permissions WHERE id = $1;

-- name: PermissionForUpdate :one
SELECT * FROM permissions WHERE id = $1 FOR UPDATE;

-- name: PermissionCreate :one
INSERT INTO permissions (id, parent_id, name, code, type, "order", status, "desc")
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: PermissionUpdate :one
UPDATE permissions
SET parent_id = CASE WHEN sqlc.arg(change_parent)::boolean THEN sqlc.narg(parent_id)::bigint ELSE parent_id END,
    name = COALESCE(sqlc.narg(name)::varchar, name),
    type = COALESCE(sqlc.narg(type)::integer, type),
    "order" = COALESCE(sqlc.narg(sort_order)::integer, "order"),
    status = COALESCE(sqlc.narg(status)::integer, status),
    "desc" = COALESCE(sqlc.narg(description)::text, "desc"),
    updated_at = statement_timestamp() AT TIME ZONE 'UTC'
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: PermissionDelete :one
DELETE FROM permissions WHERE id = $1 RETURNING id;

-- name: PermissionHasChildren :one
SELECT EXISTS (SELECT 1 FROM permissions WHERE parent_id = $1);

-- name: PermissionAncestors :many
-- UNION bounds the traversal even for a malformed legacy cycle.
WITH RECURSIVE ancestors AS (
    SELECT d.id, d.parent_id FROM permissions d WHERE d.id = $1
    UNION
    SELECT p.id, p.parent_id FROM permissions p JOIN ancestors a ON a.parent_id = p.id
)
SELECT id, parent_id FROM ancestors;
