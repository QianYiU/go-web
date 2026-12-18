-- name: SysConfigList :many
SELECT * FROM sys_configs ORDER BY id;

-- name: SysConfigByID :one
SELECT * FROM sys_configs WHERE id = $1;

-- name: SysConfigByKey :one
SELECT * FROM sys_configs WHERE key = $1;

-- name: SysConfigByIDForUpdate :one
SELECT * FROM sys_configs WHERE id = $1 FOR UPDATE;

-- name: SysConfigCreate :one
INSERT INTO sys_configs (id, name, key, value, type, "desc")
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (key) DO NOTHING
RETURNING *;

-- name: SysConfigUpdate :one
UPDATE sys_configs
SET name = $2, key = $3, value = $4, type = $5, "desc" = $6, updated_at = statement_timestamp()
WHERE id = $1
RETURNING *;

-- name: SysConfigDelete :exec
DELETE FROM sys_configs WHERE id = $1;
