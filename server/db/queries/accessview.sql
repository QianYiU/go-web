-- name: AccessViewSnapshot :many
WITH enabled_roles AS (
    SELECT r.* FROM roles r
    JOIN user_roles ur ON ur.role_id = r.id
    WHERE ur.user_id = $1 AND r.status = 1
)
-- Keep timestamps native so pgx can decode the full PostgreSQL range.
SELECT 'role'::text AS kind, r.id, r.name, r.code, r.status, r."desc", r.created_at, r.updated_at, NULL::jsonb AS menu
FROM enabled_roles r
UNION ALL
SELECT 'permission', p.id, p.name, p.code, p.status, p."desc", p.created_at, p.updated_at, NULL::jsonb
FROM permissions p
WHERE p.status = 1 AND p.id IN (
    SELECT rp.permission_id FROM role_permissions rp
    JOIN enabled_roles r ON r.id = rp.role_id
)
UNION ALL
SELECT 'menu', m.id, m.name, m.code, m.status, m."desc", m.created_at, m.updated_at,
       to_jsonb(m) - ARRAY['created_at', 'updated_at']
FROM menus m
WHERE m.status = 1 AND m.id IN (
    SELECT rm.menu_id FROM role_menus rm
    JOIN enabled_roles r ON r.id = rm.role_id
)
ORDER BY id;

-- name: AccessViewMenus :many
SELECT m.* FROM menus m
WHERE m.status = 1 AND m.id IN (
    SELECT rm.menu_id FROM user_roles ur
    JOIN roles r ON r.id = ur.role_id AND r.status = 1
    JOIN role_menus rm ON rm.role_id = r.id
    WHERE ur.user_id = $1
);
