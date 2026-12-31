-- name: SchedulerRunCount :one
SELECT count(*) FROM scheduled_task_runs
WHERE (sqlc.narg(task_id)::bigint IS NULL OR task_id = sqlc.narg(task_id))
  AND (sqlc.arg(keyword)::text = '' OR task_name ILIKE '%' || sqlc.arg(keyword)::text || '%')
  AND (sqlc.arg(status)::text = '' OR status = sqlc.arg(status))
  AND (sqlc.arg(trigger_type)::text = '' OR trigger_type = sqlc.arg(trigger_type))
  AND (sqlc.narg(started_from)::timestamptz IS NULL OR created_at >= sqlc.narg(started_from))
  AND (sqlc.narg(started_to)::timestamptz IS NULL OR created_at <= sqlc.narg(started_to));

-- name: SchedulerRunPage :many
SELECT * FROM scheduled_task_runs
WHERE (sqlc.narg(task_id)::bigint IS NULL OR task_id = sqlc.narg(task_id))
  AND (sqlc.arg(keyword)::text = '' OR task_name ILIKE '%' || sqlc.arg(keyword)::text || '%')
  AND (sqlc.arg(status)::text = '' OR status = sqlc.arg(status))
  AND (sqlc.arg(trigger_type)::text = '' OR trigger_type = sqlc.arg(trigger_type))
  AND (sqlc.narg(started_from)::timestamptz IS NULL OR created_at >= sqlc.narg(started_from))
  AND (sqlc.narg(started_to)::timestamptz IS NULL OR created_at <= sqlc.narg(started_to))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(page_size)::integer OFFSET sqlc.arg(page_offset)::bigint;

-- name: SchedulerRunFind :one
SELECT * FROM scheduled_task_runs WHERE id = $1;

-- name: SchedulerRunLock :one
SELECT * FROM scheduled_task_runs WHERE id = $1 FOR UPDATE;

-- name: SchedulerRunClaim :one
UPDATE scheduled_task_runs AS r
SET status = 'RUNNING', started_at = clock_timestamp(), finished_at = NULL,
    duration_ms = NULL, output = NULL, error_message = NULL, error_stack = NULL, skip_reason = NULL,
    lease_token = sqlc.arg(lease_token), heartbeat_at = clock_timestamp(),
    lease_expires_at = clock_timestamp() + sqlc.arg(lease_ms)::integer * interval '1 millisecond',
    attempt_count = attempt_count + 1
WHERE id = sqlc.arg(id)
  AND (status = 'QUEUED' OR (status = 'RUNNING' AND (lease_expires_at IS NULL OR lease_expires_at <= clock_timestamp())))
RETURNING *;

-- name: SchedulerRunActiveSibling :one
SELECT EXISTS (
    SELECT 1 FROM scheduled_task_runs WHERE task_id = sqlc.arg(task_id) AND id <> sqlc.arg(id)
      AND status = 'RUNNING' AND lease_expires_at > clock_timestamp()
)::boolean;

-- name: SchedulerRunHeartbeat :execrows
UPDATE scheduled_task_runs AS r
SET heartbeat_at = clock_timestamp(),
    lease_expires_at = clock_timestamp() + sqlc.arg(lease_ms)::integer * interval '1 millisecond'
WHERE id = sqlc.arg(id) AND status = 'RUNNING' AND lease_token = sqlc.arg(lease_token)
  AND lease_expires_at > clock_timestamp();

-- name: SchedulerRunFinish :one
UPDATE scheduled_task_runs AS r
SET status = sqlc.arg(status), finished_at = statement_timestamp(),
    duration_ms = LEAST(2147483647, GREATEST(0, floor(extract(epoch FROM (statement_timestamp() - started_at)) * 1000)))::integer,
    output = sqlc.narg(output), error_message = sqlc.narg(error_message), error_stack = sqlc.narg(error_stack),
    skip_reason = sqlc.narg(skip_reason), lease_token = NULL, lease_expires_at = NULL, heartbeat_at = NULL
WHERE id = sqlc.arg(id) AND status = 'RUNNING' AND lease_token = sqlc.arg(lease_token)
  AND lease_expires_at > clock_timestamp()
RETURNING *;

-- name: SchedulerRunSkip :one
UPDATE scheduled_task_runs AS r
SET status = 'SKIPPED', started_at = COALESCE(started_at, statement_timestamp()),
    finished_at = statement_timestamp(), duration_ms = 0, skip_reason = sqlc.arg(reason),
    lease_token = NULL, lease_expires_at = NULL, heartbeat_at = NULL
WHERE r.id = sqlc.arg(id)
  AND (r.status = 'QUEUED' OR (r.status = 'RUNNING' AND (r.lease_expires_at IS NULL OR r.lease_expires_at <= clock_timestamp())))
  AND (sqlc.arg(reason) IS DISTINCT FROM 'OVERLAP' OR EXISTS (
      SELECT 1 FROM scheduled_task_runs AS sibling
      WHERE sibling.task_id = r.task_id AND sibling.id <> r.id
        AND sibling.status = 'RUNNING' AND sibling.lease_expires_at > clock_timestamp()
  ))
RETURNING r.*;

-- name: SchedulerRunMarkTask :exec
UPDATE scheduled_tasks
SET last_run_at = sqlc.arg(finished_at), last_run_status = sqlc.arg(status), updated_at = clock_timestamp()
WHERE id = sqlc.arg(task_id) AND version = sqlc.arg(version)
  AND (last_run_at IS NULL OR last_run_at <= sqlc.arg(finished_at));

-- name: SchedulerRunSupersede :exec
WITH skipped AS (
    UPDATE scheduled_task_runs AS r
    SET status = 'SKIPPED', finished_at = statement_timestamp(), duration_ms = 0, skip_reason = sqlc.arg(reason),
        lease_token = NULL, lease_expires_at = NULL, heartbeat_at = NULL
    WHERE r.task_id = sqlc.arg(task_id) AND r.definition_version <= sqlc.arg(through_version)
      AND status IN ('QUEUED', 'RUNNING')
    RETURNING r.execution_key, r.id, r.task_id, r.status, r.finished_at
)
INSERT INTO scheduled_task_execution_tombstones (execution_key, run_id, task_id, terminal_status, completed_at)
SELECT execution_key, id, task_id, status, finished_at FROM skipped
ON CONFLICT (execution_key) DO NOTHING;

-- name: SchedulerRunTombstone :exec
INSERT INTO scheduled_task_execution_tombstones (execution_key, run_id, task_id, terminal_status, completed_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (execution_key) DO NOTHING;

-- name: SchedulerRunDelete :exec
WITH retained AS (
    INSERT INTO scheduled_task_execution_tombstones (execution_key, run_id, task_id, terminal_status, completed_at, created_at)
    SELECT r.execution_key, r.id, r.task_id, r.status, COALESCE(r.finished_at, r.created_at), clock_timestamp()
    FROM scheduled_task_runs AS r WHERE r.id = $1
    ON CONFLICT (execution_key) DO UPDATE SET created_at = clock_timestamp()
    RETURNING execution_key
)
DELETE FROM scheduled_task_runs AS r USING retained
WHERE r.id = $1 AND r.execution_key = retained.execution_key;

-- name: SchedulerRunCleanBatch :one
WITH candidates AS MATERIALIZED (
    SELECT id, execution_key, task_id, status, COALESCE(finished_at, created_at) AS completed_at
    FROM scheduled_task_runs
    WHERE status IN ('SUCCESS', 'FAILED', 'SKIPPED') AND trigger_type <> 'MANUAL'
      AND (sqlc.narg(retention_days)::integer IS NULL OR
           finished_at < statement_timestamp() - sqlc.narg(retention_days)::integer * interval '1 day')
    ORDER BY finished_at, id
    LIMIT sqlc.arg(batch_size)::integer
    FOR UPDATE SKIP LOCKED
), tombstoned AS (
    INSERT INTO scheduled_task_execution_tombstones (execution_key, run_id, task_id, terminal_status, completed_at, created_at)
    SELECT execution_key, id, task_id, status, completed_at, clock_timestamp() FROM candidates
    ON CONFLICT (execution_key) DO UPDATE SET created_at = clock_timestamp()
    RETURNING execution_key
), deleted AS (
    DELETE FROM scheduled_task_runs AS r
    USING tombstoned
    WHERE r.execution_key = tombstoned.execution_key
    RETURNING r.id
)
SELECT count(*)::bigint FROM deleted;

-- name: SchedulerRunRecoverable :many
SELECT r.* FROM scheduled_task_runs AS r
JOIN scheduled_tasks AS t ON t.id = r.task_id AND t.version = r.definition_version
WHERE (r.status = 'QUEUED' OR (r.status = 'RUNNING' AND (r.lease_expires_at IS NULL OR r.lease_expires_at <= statement_timestamp())))
  AND (r.trigger_type = 'MANUAL' OR t.status = 1)
ORDER BY r.recovery_attempted_at NULLS FIRST, r.created_at, r.id
LIMIT sqlc.arg(batch_size)::integer;

-- name: SchedulerRunTouchRecovery :exec
UPDATE scheduled_task_runs SET recovery_attempted_at = clock_timestamp()
WHERE id = $1 AND status IN ('QUEUED', 'RUNNING');
