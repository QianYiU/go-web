-- name: SchedulerDefinitionNow :one
SELECT clock_timestamp()::timestamptz;

-- name: SchedulerDefinitionCount :one
SELECT count(*) FROM scheduled_tasks
WHERE (sqlc.arg(keyword)::text = '' OR name ILIKE '%' || sqlc.arg(keyword)::text || '%')
  AND (sqlc.narg(status)::integer IS NULL OR status = sqlc.narg(status))
  AND (sqlc.arg(handler_key)::text = '' OR handler_key = sqlc.arg(handler_key));

-- name: SchedulerDefinitionPage :many
SELECT * FROM scheduled_tasks
WHERE (sqlc.arg(keyword)::text = '' OR name ILIKE '%' || sqlc.arg(keyword)::text || '%')
  AND (sqlc.narg(status)::integer IS NULL OR status = sqlc.narg(status))
  AND (sqlc.arg(handler_key)::text = '' OR handler_key = sqlc.arg(handler_key))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(page_size)::integer OFFSET sqlc.arg(page_offset)::bigint;

-- name: SchedulerDefinitionFind :one
SELECT * FROM scheduled_tasks WHERE id = $1;

-- name: SchedulerDefinitionTryExecutionLock :one
SELECT pg_try_advisory_xact_lock(sqlc.arg(task_id)::bigint)::boolean;

-- name: SchedulerDefinitionLock :one
SELECT * FROM scheduled_tasks WHERE id = $1 FOR UPDATE;

-- name: SchedulerDefinitionHasLiveLease :one
-- Lock before checking expiry so an in-flight heartbeat cannot renew a
-- seemingly expired lease between the check and superseding the run.
WITH running AS MATERIALIZED (
    SELECT lease_expires_at FROM scheduled_task_runs
    WHERE task_id = sqlc.arg(task_id)::bigint AND status = 'RUNNING'
    FOR UPDATE
)
SELECT EXISTS(SELECT 1 FROM running WHERE lease_expires_at > clock_timestamp())::boolean;

-- name: SchedulerDefinitionCreate :one
INSERT INTO scheduled_tasks
    (id, name, handler_key, parameters, cron_expression, timezone, status, timeout_ms, sync_status, description, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, sqlc.arg(actor_id), sqlc.arg(actor_id))
RETURNING *;

-- name: SchedulerDefinitionUpdate :one
UPDATE scheduled_tasks
SET name = $2, handler_key = $3, parameters = $4, cron_expression = $5, timezone = $6,
    status = $7, timeout_ms = $8, description = $9, updated_by = $10,
    version = version + 1, sync_status = 'PENDING', next_run_at = NULL, updated_at = clock_timestamp()
WHERE id = $1 AND version = sqlc.arg(expected_version)
RETURNING *;

-- name: SchedulerDefinitionDelete :execrows
DELETE FROM scheduled_tasks WHERE id = $1 AND version = $2;
