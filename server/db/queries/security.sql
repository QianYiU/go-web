-- name: SecurityLockPolicy :exec
SELECT pg_advisory_xact_lock(745901, 1);

-- name: SecurityLockUsers :exec
SELECT id FROM users WHERE id = ANY(sqlc.arg(ids)::bigint[]) ORDER BY id FOR UPDATE;

-- name: SecurityLockSessions :many
SELECT id, user_id FROM auth_sessions
WHERE id = ANY(sqlc.arg(session_ids)::uuid[]) OR user_id = ANY(sqlc.arg(user_ids)::bigint[])
ORDER BY id FOR UPDATE;

-- name: SecurityActor :one
-- A single snapshot for the verified subject/session and all active grants.
-- Authentication alone does not need to load the menu tree or grant IDs.
WITH active_roles AS (
    SELECT r.id, r.code, r.system_key
    FROM user_roles ur JOIN roles r ON r.id = ur.role_id
    WHERE ur.user_id = sqlc.arg(user_id) AND r.status = 1
), active_permissions AS (
    SELECT DISTINCT p.id, p.code
    FROM active_roles r JOIN role_permissions rp ON rp.role_id = r.id
    JOIN permissions p ON p.id = rp.permission_id AND p.status = 1
)
SELECT u.id, u.username,
    ARRAY(SELECT code FROM active_roles ORDER BY code)::text[] AS roles,
    ARRAY(SELECT code FROM active_permissions ORDER BY code)::text[] AS permissions,
    EXISTS(SELECT 1 FROM active_roles WHERE system_key = 'super_admin') AS is_super_admin,
    ARRAY(SELECT id FROM active_permissions WHERE sqlc.arg(with_scope)::boolean ORDER BY id)::bigint[] AS permission_ids,
    ARRAY(SELECT DISTINCT m.id FROM active_roles r JOIN role_menus rm ON rm.role_id = r.id
          JOIN menus m ON m.id = rm.menu_id AND m.status = 1
          WHERE sqlc.arg(with_scope)::boolean ORDER BY m.id)::bigint[] AS menu_ids
FROM users u JOIN auth_sessions s ON s.user_id = u.id
WHERE u.id = sqlc.arg(user_id) AND u.status = 1 AND s.id = sqlc.arg(session_id)
  AND s.revoked_at IS NULL AND s.expires_at > (statement_timestamp() AT TIME ZONE 'UTC');

-- name: SecurityQueuedActor :one
-- A manually submitted job rechecks current grants without an HTTP session.
SELECT u.id, u.username,
    ARRAY(SELECT DISTINCT p.code FROM user_roles ur
          JOIN roles r ON r.id = ur.role_id AND r.status = 1
          JOIN role_permissions rp ON rp.role_id = r.id
          JOIN permissions p ON p.id = rp.permission_id AND p.status = 1
          WHERE ur.user_id = u.id ORDER BY p.code)::text[] AS permissions
FROM users u WHERE u.id = $1 AND u.status = 1;

-- name: SecurityUserScopes :many
-- Target assignments include disabled grants to prevent laundering them.
SELECT u.id,
    EXISTS(SELECT 1 FROM user_roles ur JOIN roles r ON r.id = ur.role_id
           WHERE ur.user_id = u.id AND r.system_key = 'super_admin') AS protected,
    ARRAY(SELECT DISTINCT rp.permission_id FROM user_roles ur
          JOIN role_permissions rp ON rp.role_id = ur.role_id
          WHERE ur.user_id = u.id ORDER BY rp.permission_id)::bigint[] AS permission_ids
FROM users u WHERE u.id = ANY(sqlc.arg(ids)::bigint[]) ORDER BY u.id;

-- name: SecurityRoleScopes :many
SELECT r.id, r.system_key,
    EXISTS(SELECT 1 WHERE r.system_key = 'super_admin'
        UNION ALL
        SELECT 1 FROM user_roles target JOIN user_roles privileged ON privileged.user_id = target.user_id
        JOIN roles system_role ON system_role.id = privileged.role_id
        WHERE target.role_id = r.id AND system_role.system_key = 'super_admin'
    ) AS protected,
    ARRAY(SELECT rp.permission_id FROM role_permissions rp
          WHERE rp.role_id = r.id ORDER BY rp.permission_id)::bigint[] AS permission_ids
FROM roles r WHERE r.id = ANY(sqlc.arg(ids)::bigint[]) ORDER BY r.id;

-- name: SecurityOtherAdmin :one
SELECT EXISTS(SELECT 1 FROM users u JOIN user_roles ur ON ur.user_id = u.id
              JOIN roles r ON r.id = ur.role_id
              WHERE r.system_key = 'super_admin' AND r.status = 1 AND u.status = 1 AND u.id <> $1);
