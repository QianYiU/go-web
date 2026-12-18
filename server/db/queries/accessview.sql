-- name: AccessViewRoles :many
SELECT r.* FROM roles r
JOIN user_roles ur ON ur.role_id = r.id
WHERE ur.user_id = $1 AND r.status = 1
ORDER BY r.id;

-- name: AccessViewPermissions :many
SELECT p.* FROM permissions p
WHERE p.status = 1 AND p.id IN (
    SELECT rp.permission_id FROM user_roles ur
    JOIN roles r ON r.id = ur.role_id AND r.status = 1
    JOIN role_permissions rp ON rp.role_id = r.id
    WHERE ur.user_id = $1
)
ORDER BY p.id;

-- name: AccessViewMenus :many
SELECT m.* FROM menus m
WHERE m.status = 1 AND m.id IN (
    SELECT rm.menu_id FROM user_roles ur
    JOIN roles r ON r.id = ur.role_id AND r.status = 1
    JOIN role_menus rm ON rm.role_id = r.id
    WHERE ur.user_id = $1
);
