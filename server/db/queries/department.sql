-- name: DepartmentList :many
SELECT * FROM departments ORDER BY COALESCE("order", 0), id;

-- name: DepartmentByID :one
SELECT * FROM departments WHERE id = $1;

-- name: DepartmentForUpdate :one
SELECT * FROM departments WHERE id = $1 FOR UPDATE;

-- name: DepartmentCreate :one
INSERT INTO departments (id, parent_id, name, code, leader, phone, email, "order", status, "desc")
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING *;

-- name: DepartmentUpdate :one
UPDATE departments
SET parent_id = CASE WHEN sqlc.arg(change_parent)::boolean THEN sqlc.narg(parent_id)::bigint ELSE parent_id END,
    name = COALESCE(sqlc.narg(name)::varchar, name),
    code = COALESCE(sqlc.narg(code)::varchar, code),
    leader = COALESCE(sqlc.narg(leader)::varchar, leader),
    phone = COALESCE(sqlc.narg(phone)::varchar, phone),
    email = COALESCE(sqlc.narg(email)::varchar, email),
    "order" = COALESCE(sqlc.narg(sort_order)::integer, "order"),
    status = COALESCE(sqlc.narg(status)::integer, status),
    "desc" = COALESCE(sqlc.narg(description)::text, "desc"),
    updated_at = statement_timestamp() AT TIME ZONE 'UTC'
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: DepartmentDelete :one
DELETE FROM departments WHERE id = $1 RETURNING id;

-- name: DepartmentHasChildren :one
SELECT EXISTS (SELECT 1 FROM departments WHERE parent_id = $1);

-- name: DepartmentAncestors :many
-- UNION bounds the traversal even for a malformed legacy cycle.
WITH RECURSIVE ancestors AS (
    SELECT d.id, d.parent_id FROM departments d WHERE d.id = $1
    UNION
    SELECT p.id, p.parent_id FROM departments p JOIN ancestors a ON a.parent_id = p.id
)
SELECT id, parent_id FROM ancestors;

-- name: DepartmentLockTree :exec
SELECT pg_advisory_xact_lock(hashtextextended('departments-tree', 0));

-- name: DepartmentCodeExists :one
SELECT EXISTS (SELECT 1 FROM departments WHERE code = $1);
