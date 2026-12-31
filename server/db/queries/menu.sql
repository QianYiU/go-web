-- name: MenuList :many
SELECT * FROM menus;

-- name: MenuByID :one
SELECT * FROM menus WHERE id = $1;

-- name: MenuCreate :one
INSERT INTO menus (
    id, parent_id, name, code, type, path, icon, component, redirect, "order",
    status, hidden, disabled, keep_alive, affix, external_link, caption
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
RETURNING *;

-- name: MenuUpdate :one
UPDATE menus
SET parent_id = CASE WHEN sqlc.arg(change_parent)::boolean THEN sqlc.narg(parent_id)::bigint ELSE parent_id END,
    name = COALESCE(sqlc.narg(name)::varchar, name),
    code = COALESCE(sqlc.narg(code)::varchar, code),
    type = COALESCE(sqlc.narg(type)::integer, type),
    path = COALESCE(sqlc.narg(path)::varchar, path),
    icon = COALESCE(sqlc.narg(icon)::varchar, icon),
    component = COALESCE(sqlc.narg(component)::varchar, component),
    redirect = COALESCE(sqlc.narg(redirect)::varchar, redirect),
    "order" = COALESCE(sqlc.narg(sort_order)::integer, "order"),
    status = COALESCE(sqlc.narg(status)::integer, status),
    hidden = COALESCE(sqlc.narg(hidden)::boolean, hidden),
    disabled = COALESCE(sqlc.narg(disabled)::boolean, disabled),
    keep_alive = COALESCE(sqlc.narg(keep_alive)::boolean, keep_alive),
    affix = COALESCE(sqlc.narg(affix)::boolean, affix),
    external_link = COALESCE(sqlc.narg(external_link)::varchar, external_link),
    caption = COALESCE(sqlc.narg(caption)::varchar, caption),
    updated_at = statement_timestamp() AT TIME ZONE 'UTC'
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: MenuDelete :one
DELETE FROM menus WHERE id = $1 RETURNING id;

-- name: MenuHasChildren :one
SELECT EXISTS (SELECT 1 FROM menus WHERE parent_id = $1);

-- name: MenuAncestors :many
-- UNION bounds traversal even for a malformed legacy cycle.
WITH RECURSIVE ancestors AS (
    SELECT m.id, m.parent_id FROM menus m WHERE m.id = $1
    UNION
    SELECT m.id, m.parent_id FROM menus m JOIN ancestors a ON a.parent_id = m.id
)
SELECT a.id, a.parent_id FROM ancestors a;

-- name: MenuMoveMissingGrants :one
WITH RECURSIVE subtree AS (
    SELECT m.id FROM menus m WHERE m.id = sqlc.arg(menu_id)
    UNION
    SELECT m.id FROM menus m JOIN subtree s ON m.parent_id = s.id
), affected_roles AS (
    SELECT DISTINCT rm.role_id FROM role_menus rm JOIN subtree s ON s.id = rm.menu_id
)
SELECT EXISTS (
    SELECT 1
    FROM affected_roles r
    WHERE EXISTS (
        SELECT 1 FROM unnest(sqlc.arg(ancestor_ids)::bigint[]) AS ancestor(id)
        WHERE NOT EXISTS (
            SELECT 1 FROM role_menus rm WHERE rm.role_id = r.role_id AND rm.menu_id = ancestor.id
        )
    )
);

-- name: MenuLockTree :exec
SELECT pg_advisory_xact_lock(hashtextextended('menus-tree', 0));

-- name: MenuCodeExists :one
SELECT EXISTS (SELECT 1 FROM menus WHERE code = $1);
