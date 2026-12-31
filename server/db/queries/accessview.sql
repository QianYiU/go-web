-- name: AccessViewSnapshot :one
WITH enabled_roles AS (
    SELECT r.* FROM roles r
    JOIN user_roles ur ON ur.role_id = r.id
    WHERE ur.user_id = $1 AND r.status = 1
)
SELECT jsonb_build_object(
    'roles', COALESCE((
        SELECT jsonb_agg(r ORDER BY r.id) FROM enabled_roles r
    ), '[]'::jsonb),
    'permissions', COALESCE((
        SELECT jsonb_agg(p ORDER BY p.id) FROM permissions p
        WHERE p.status = 1 AND p.id IN (
            SELECT rp.permission_id FROM role_permissions rp
            JOIN enabled_roles r ON r.id = rp.role_id
        )
    ), '[]'::jsonb),
    'menus', COALESCE((
        SELECT jsonb_agg(m) FROM menus m
        WHERE m.status = 1 AND m.id IN (
            SELECT rm.menu_id FROM role_menus rm
            JOIN enabled_roles r ON r.id = rm.role_id
        )
    ), '[]'::jsonb)
)::jsonb AS grants;

-- name: AccessViewMenus :many
SELECT m.* FROM menus m
WHERE m.status = 1 AND m.id IN (
    SELECT rm.menu_id FROM user_roles ur
    JOIN roles r ON r.id = ur.role_id AND r.status = 1
    JOIN role_menus rm ON rm.role_id = r.id
    WHERE ur.user_id = $1
);
