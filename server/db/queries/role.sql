-- name: RoleAccess :one
-- Return existing grants regardless of status. Only the system administrator
-- can assign the entire catalog, including disabled entries.
SELECT ARRAY(SELECT rp.permission_id FROM role_permissions rp
             WHERE rp.role_id = r.id ORDER BY rp.permission_id)::bigint[] AS permission_ids,
       ARRAY(SELECT rm.menu_id FROM role_menus rm
             WHERE rm.role_id = r.id ORDER BY rm.menu_id)::bigint[] AS menu_ids,
       ARRAY(SELECT p.id FROM permissions p WHERE sqlc.arg(all_grants)::boolean
             ORDER BY p.id)::bigint[] AS all_permission_ids,
       ARRAY(SELECT m.id FROM menus m WHERE sqlc.arg(all_grants)::boolean
             ORDER BY m.id)::bigint[] AS all_menu_ids
FROM roles r WHERE r.id = sqlc.arg(role_id);

-- name: RoleLockForAccess :one
SELECT id FROM roles WHERE id = $1 FOR UPDATE;

-- name: RoleMenuParents :many
SELECT id, parent_id FROM menus;

-- name: RoleCountPermissions :one
SELECT count(*) FROM permissions WHERE id = ANY(sqlc.arg(ids)::bigint[]);

-- name: RoleClearPermissions :exec
DELETE FROM role_permissions WHERE role_id = $1;

-- name: RoleClearMenus :exec
DELETE FROM role_menus WHERE role_id = $1;

-- name: RoleGrantPermissions :exec
INSERT INTO role_permissions (role_id, permission_id)
SELECT sqlc.arg(role_id)::bigint, unnest(sqlc.arg(ids)::bigint[]);

-- name: RoleGrantMenus :exec
INSERT INTO role_menus (role_id, menu_id)
SELECT sqlc.arg(role_id)::bigint, unnest(sqlc.arg(ids)::bigint[]);

-- name: RoleList :many
SELECT * FROM roles ORDER BY created_at DESC, id DESC;

-- name: RoleByID :one
SELECT * FROM roles WHERE id = $1;

-- name: RoleForUpdate :one
SELECT * FROM roles WHERE id = $1 FOR UPDATE;

-- name: RoleCreate :one
INSERT INTO roles (id, name, code, "order", status, "desc")
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: RoleUpdate :one
UPDATE roles
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    "order" = COALESCE(sqlc.narg(sort_order)::integer, "order"),
    status = COALESCE(sqlc.narg(status)::integer, status),
    "desc" = COALESCE(sqlc.narg(description)::text, "desc"),
    updated_at = statement_timestamp() AT TIME ZONE 'UTC'
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: RoleDelete :one
DELETE FROM roles WHERE id = $1 RETURNING id;
