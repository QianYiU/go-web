-- name: AuditLoginLogCount :one
SELECT count(*) FROM login_logs WHERE sqlc.arg(keyword)::text = '' OR username LIKE '%' || sqlc.arg(keyword)::text || '%';

-- name: AuditLoginLogList :many
SELECT * FROM login_logs WHERE sqlc.arg(keyword)::text = '' OR username LIKE '%' || sqlc.arg(keyword)::text || '%'
ORDER BY created_at DESC, id DESC LIMIT sqlc.arg(page_size)::integer OFFSET sqlc.arg(page_offset)::bigint;

-- name: AuditOperationLogCount :one
SELECT count(*) FROM operation_logs WHERE sqlc.arg(keyword)::text = '' OR module LIKE '%' || sqlc.arg(keyword)::text || '%';

-- name: AuditOperationLogList :many
SELECT * FROM operation_logs WHERE sqlc.arg(keyword)::text = '' OR module LIKE '%' || sqlc.arg(keyword)::text || '%'
ORDER BY created_at DESC, id DESC LIMIT sqlc.arg(page_size)::integer OFFSET sqlc.arg(page_offset)::bigint;

-- name: AuditLoginLogCanDelete :one
SELECT (created_at < sqlc.arg(cutoff)::timestamp)::boolean AS eligible
FROM login_logs WHERE id = sqlc.arg(id) FOR UPDATE;

-- name: AuditOperationLogCanDelete :one
SELECT (category = 'operation' AND created_at < sqlc.arg(cutoff)::timestamp)::boolean AS eligible
FROM operation_logs WHERE id = sqlc.arg(id) FOR UPDATE;

-- name: AuditLoginLogDelete :execrows
DELETE FROM login_logs WHERE id = sqlc.arg(id) AND created_at < sqlc.arg(cutoff)::timestamp;

-- name: AuditOperationLogDelete :execrows
DELETE FROM operation_logs WHERE id = sqlc.arg(id) AND category = 'operation' AND created_at < sqlc.arg(cutoff)::timestamp;

-- name: AuditLoginLogCleanBatch :execrows
WITH candidates AS (
  SELECT id FROM login_logs WHERE created_at < sqlc.arg(cutoff)::timestamp
  ORDER BY created_at, id LIMIT sqlc.arg(batch_size)::integer FOR UPDATE SKIP LOCKED
)
DELETE FROM login_logs AS target USING candidates WHERE target.id = candidates.id;

-- name: AuditOperationLogCleanBatch :execrows
WITH candidates AS (
  SELECT id FROM operation_logs WHERE category = 'operation' AND created_at < sqlc.arg(cutoff)::timestamp
  ORDER BY created_at, id LIMIT sqlc.arg(batch_size)::integer FOR UPDATE SKIP LOCKED
)
DELETE FROM operation_logs AS target USING candidates WHERE target.id = candidates.id;

-- name: AuditLoginLogExpired :one
SELECT EXISTS (SELECT 1 FROM login_logs WHERE created_at < sqlc.arg(cutoff)::timestamp);

-- name: AuditOperationLogExpired :one
SELECT EXISTS (SELECT 1 FROM operation_logs WHERE category = 'operation' AND created_at < sqlc.arg(cutoff)::timestamp);

-- name: AuditLoginLogExpiredCount :one
SELECT count(*) FROM login_logs WHERE created_at < sqlc.arg(cutoff)::timestamp;

-- name: AuditOperationLogExpiredCount :one
SELECT count(*) FROM operation_logs WHERE category = 'operation' AND created_at < sqlc.arg(cutoff)::timestamp;
