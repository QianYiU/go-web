-- name: SeedHasCoreData :one
SELECT EXISTS (SELECT 1 FROM users)
    OR EXISTS (SELECT 1 FROM roles)
    OR EXISTS (SELECT 1 FROM menus)
    OR EXISTS (SELECT 1 FROM permissions) AS has_core_data;

-- name: SeedEnsureDepartment :one
WITH inserted AS (
    INSERT INTO departments (id, parent_id, name, code, leader, phone, email, "order", "desc")
    VALUES (sqlc.arg(id), sqlc.narg(parent_id), sqlc.arg(name), sqlc.arg(code), sqlc.narg(leader),
        sqlc.narg(phone), sqlc.narg(email), sqlc.arg(sort_order)::integer, sqlc.narg(description))
    ON CONFLICT (code) DO NOTHING
    RETURNING id
)
SELECT id FROM inserted
UNION ALL
SELECT id FROM departments WHERE code = sqlc.arg(code)
LIMIT 1;

-- name: SeedEnsurePosition :one
WITH inserted AS (
    INSERT INTO positions (id, name, code, "order", "desc")
    VALUES (sqlc.arg(id), sqlc.arg(name), sqlc.arg(code), sqlc.arg(sort_order)::integer, sqlc.narg(description))
    ON CONFLICT (code) DO NOTHING
    RETURNING id
)
SELECT id FROM inserted
UNION ALL
SELECT id FROM positions WHERE code = sqlc.arg(code)
LIMIT 1;

-- name: SeedInsertRole :exec
INSERT INTO roles (id, name, code, system_key, "order", "desc")
VALUES (sqlc.arg(id), sqlc.arg(name), sqlc.arg(code), sqlc.narg(system_key),
    sqlc.arg(sort_order)::integer, sqlc.narg(description));

-- name: SeedEnsurePermission :exec
INSERT INTO permissions (id, name, code, type, "order", is_system)
VALUES (sqlc.arg(id), sqlc.arg(name), sqlc.arg(code), sqlc.arg(type),
    sqlc.arg(sort_order)::integer, true)
ON CONFLICT (code) DO NOTHING;

-- name: SeedPermissionIsSystem :one
SELECT is_system FROM permissions WHERE code = $1;

-- name: SeedFindMenu :one
SELECT id FROM menus WHERE code = $1;

-- name: SeedEnsureMenu :one
WITH inserted AS (
    INSERT INTO menus (id, parent_id, name, code, type, "order", path, icon, caption,
        info, disabled, auth, hidden, external_link, component, redirect, keep_alive, affix, "desc")
    VALUES (sqlc.arg(id), sqlc.narg(parent_id), sqlc.arg(name), sqlc.arg(code), sqlc.arg(type),
        sqlc.arg(sort_order)::integer, sqlc.narg(path), sqlc.narg(icon), sqlc.narg(caption),
        sqlc.narg(info), sqlc.arg(disabled)::boolean, sqlc.narg(auth), sqlc.arg(hidden)::boolean,
        sqlc.narg(external_link), sqlc.narg(component), sqlc.narg(redirect), sqlc.arg(keep_alive)::boolean,
        sqlc.arg(affix)::boolean, sqlc.narg(description))
    ON CONFLICT (code) DO NOTHING
    RETURNING id
)
SELECT id FROM inserted
UNION ALL
SELECT id FROM menus WHERE code = sqlc.arg(code)
LIMIT 1;

-- name: SeedInsertUser :exec
INSERT INTO users (id, email, username, password_hash, nickname, gender, dept_id)
VALUES (sqlc.arg(id), sqlc.arg(email), sqlc.arg(username), sqlc.arg(password_hash),
    sqlc.narg(nickname), sqlc.arg(gender), sqlc.narg(dept_id));

-- name: SeedGrantUserRole :exec
INSERT INTO user_roles (user_id, role_id) VALUES ($1, $2);

-- name: SeedGrantUserPosition :exec
INSERT INTO user_positions (user_id, position_id) VALUES ($1, $2);

-- name: SeedGrantPermissionsByCode :exec
INSERT INTO role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM roles r CROSS JOIN permissions p
WHERE (r.code = ANY(sqlc.arg(role_codes)::varchar[])
    OR (sqlc.arg(include_system_admin)::boolean AND r.system_key = 'super_admin'))
    AND p.code = ANY(sqlc.arg(permission_codes)::varchar[])
ON CONFLICT (role_id, permission_id) DO NOTHING;

-- name: SeedGrantMenusByCode :exec
INSERT INTO role_menus (role_id, menu_id)
SELECT r.id, m.id
FROM roles r CROSS JOIN menus m
WHERE (r.code = ANY(sqlc.arg(role_codes)::varchar[])
    OR (sqlc.arg(include_system_admin)::boolean AND r.system_key = 'super_admin'))
    AND m.code = ANY(sqlc.arg(menu_codes)::varchar[])
ON CONFLICT (role_id, menu_id) DO NOTHING;

-- name: SeedGrantTaskMenu :exec
WITH RECURSIVE task_menu AS (
    SELECT id, parent_id FROM menus WHERE code = 'monitor:scheduled-task'
    UNION
    SELECT parent.id, parent.parent_id
    FROM menus parent JOIN task_menu child ON parent.id = child.parent_id
    WHERE parent.type IN (0, 1) AND parent.code IN ('management', 'monitor', 'monitor:cat')
)
INSERT INTO role_menus (role_id, menu_id)
SELECT r.id, m.id FROM roles r CROSS JOIN task_menu m
WHERE r.code IN ('admin', 'auditor') OR r.system_key = 'super_admin'
ON CONFLICT (role_id, menu_id) DO NOTHING;

-- name: SeedEnsureDictType :one
WITH inserted AS (
    INSERT INTO dict_types (id, name, code, "desc")
    VALUES (sqlc.arg(id), sqlc.arg(name), sqlc.arg(code), sqlc.narg(description))
    ON CONFLICT (code) DO NOTHING
    RETURNING id
)
SELECT id FROM inserted
UNION ALL
SELECT id FROM dict_types WHERE code = sqlc.arg(code)
LIMIT 1;

-- name: SeedInsertDictItem :exec
INSERT INTO dict_items (id, dict_type_id, label, value, "order", css_class, tag_type, "desc")
VALUES (sqlc.arg(id), sqlc.arg(dict_type_id), sqlc.arg(label), sqlc.arg(value),
    sqlc.arg(sort_order)::integer, sqlc.narg(css_class), sqlc.narg(tag_type), sqlc.narg(description))
ON CONFLICT (dict_type_id, value) DO NOTHING;

-- name: SeedInsertConfig :exec
INSERT INTO sys_configs (id, name, key, value, type, is_built_in, "desc")
VALUES (sqlc.arg(id), sqlc.arg(name), sqlc.arg(key), sqlc.arg(value), sqlc.arg(type),
    true, sqlc.narg(description))
ON CONFLICT (key) DO NOTHING;

-- name: SeedInsertNotice :exec
INSERT INTO notices (id, title, content, type, created_by)
SELECT sqlc.arg(id)::bigint, sqlc.arg(title)::varchar, sqlc.arg(content)::text,
    sqlc.arg(type)::integer, sqlc.narg(created_by)::bigint
WHERE NOT EXISTS (SELECT 1 FROM notices WHERE title = sqlc.arg(title)::varchar);

-- name: SeedMarkCanonicalRole :exec
UPDATE roles
SET system_key = 'super_admin'
WHERE code = 'super_admin' AND system_key IS NULL
    AND NOT EXISTS (SELECT 1 FROM roles WHERE system_key = 'super_admin');

-- name: SeedMarkSystemPermissions :exec
UPDATE permissions SET is_system = true
WHERE code = ANY(sqlc.arg(permission_codes)::varchar[]) AND NOT is_system;

-- name: SeedGrantFileViewFromUpload :exec
INSERT INTO role_permissions (role_id, permission_id)
SELECT existing.role_id, view_permission.id
FROM role_permissions existing
JOIN permissions upload_permission ON upload_permission.id = existing.permission_id
CROSS JOIN permissions view_permission
WHERE upload_permission.code = 'file:upload' AND view_permission.code = 'file:view'
ON CONFLICT (role_id, permission_id) DO NOTHING;

-- name: SeedLockCleanupRegistration :exec
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(lock_name)::text, 0));

-- name: SeedFindCleanupTask :one
SELECT id FROM scheduled_tasks WHERE handler_key = $1 ORDER BY id LIMIT 1;

-- name: SeedInsertCleanupTask :exec
INSERT INTO scheduled_tasks (id, name, handler_key, parameters, cron_expression,
    timezone, status, timeout_ms, sync_status, description)
VALUES (sqlc.arg(id), sqlc.arg(name), sqlc.arg(handler_key), sqlc.arg(parameters)::jsonb,
    sqlc.arg(cron_expression), 'Asia/Shanghai', 0, sqlc.arg(timeout_ms), 'SYNCED', sqlc.narg(description));
