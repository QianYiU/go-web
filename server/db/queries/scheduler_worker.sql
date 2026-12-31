-- name: SchedulerWorkerDue :many
SELECT id FROM scheduled_tasks
WHERE status = 1 AND next_run_at <= statement_timestamp()
ORDER BY next_run_at, id LIMIT sqlc.arg(batch_size)::integer;

-- name: SchedulerWorkerLockDue :one
SELECT * FROM scheduled_tasks
WHERE id = $1 AND status = 1 AND next_run_at <= statement_timestamp()
FOR UPDATE SKIP LOCKED;

-- name: SchedulerWorkerOccurrenceExists :one
SELECT EXISTS (
    SELECT 1 FROM scheduled_task_runs WHERE execution_key = ANY(sqlc.arg(execution_keys)::text[])
    UNION ALL
    SELECT 1 FROM scheduled_task_execution_tombstones WHERE execution_key = ANY(sqlc.arg(execution_keys)::text[])
)::boolean;

-- name: SchedulerWorkerUnsynced :many
SELECT id, version FROM scheduled_tasks
WHERE id > sqlc.arg(after_id)::bigint
  AND (sync_status <> 'SYNCED' OR (status = 1) <> (next_run_at IS NOT NULL))
ORDER BY id LIMIT sqlc.arg(batch_size)::integer;

-- name: SchedulerWorkerSync :exec
UPDATE scheduled_tasks
SET next_run_at = sqlc.narg(next_run_at), sync_status = 'SYNCED', updated_at = clock_timestamp()
WHERE id = sqlc.arg(id) AND version = sqlc.arg(version);

-- name: SchedulerWorkerDeferNext :exec
UPDATE scheduled_tasks
SET next_run_at = NULL, sync_status = 'FAILED', updated_at = clock_timestamp()
WHERE id = sqlc.arg(id) AND version = sqlc.arg(version) AND status = 1 AND next_run_at IS NOT NULL;

-- name: SchedulerWorkerEvents :many
SELECT id FROM scheduled_task_outbox
WHERE (status IN ('PENDING', 'FAILED') AND available_at <= statement_timestamp())
   OR (status = 'PROCESSING' AND (claimed_at IS NULL OR claimed_at < statement_timestamp() - interval '5 minutes'))
ORDER BY id LIMIT sqlc.arg(batch_size)::integer;

-- name: SchedulerWorkerClaim :one
UPDATE scheduled_task_outbox
SET status = 'PROCESSING', claimed_at = statement_timestamp(), attempt_count = attempt_count + 1,
    updated_at = statement_timestamp()
WHERE id = $1 AND ((status IN ('PENDING', 'FAILED') AND available_at <= statement_timestamp())
   OR (status = 'PROCESSING' AND (claimed_at IS NULL OR claimed_at < statement_timestamp() - interval '5 minutes')))
RETURNING *;

-- name: SchedulerWorkerAck :exec
UPDATE scheduled_task_outbox
SET status = 'SYNCED', synced_at = statement_timestamp(), claimed_at = NULL,
    last_error = NULL, updated_at = statement_timestamp()
WHERE id = $1 AND status = 'PROCESSING' AND attempt_count = $2;

-- name: SchedulerWorkerRetry :exec
WITH failed AS (
    UPDATE scheduled_task_outbox AS o
    SET status = 'FAILED', claimed_at = NULL, last_error = sqlc.arg(last_error),
        available_at = statement_timestamp() + sqlc.arg(delay_seconds)::integer * interval '1 second',
        updated_at = statement_timestamp()
    WHERE o.id = sqlc.arg(id) AND o.status = 'PROCESSING' AND o.attempt_count = sqlc.arg(attempt_count)
    RETURNING o.task_id, o.task_version, o.operation
)
UPDATE scheduled_tasks AS t SET sync_status = 'FAILED', updated_at = statement_timestamp()
FROM failed
WHERE failed.operation IN ('UPSERT', 'REMOVE') AND t.id = failed.task_id AND t.version = failed.task_version;

-- name: SchedulerWorkerPendingDelivery :one
SELECT EXISTS (
    SELECT 1 FROM scheduled_task_outbox
    WHERE event_key = $1 AND status <> 'SYNCED'
)::boolean;

-- name: SchedulerWorkerClean :execrows
DELETE FROM scheduled_task_outbox WHERE id IN (
    SELECT o.id FROM scheduled_task_outbox AS o
    WHERE o.status = 'SYNCED'
      AND o.synced_at < statement_timestamp() - sqlc.arg(retention_days)::integer * interval '1 day'
    ORDER BY o.synced_at, o.id LIMIT sqlc.arg(batch_size)::integer
    FOR UPDATE SKIP LOCKED
);

-- name: SchedulerWorkerCleanTombstones :execrows
DELETE FROM scheduled_task_execution_tombstones AS expired
WHERE expired.created_at < statement_timestamp() - sqlc.arg(retention_days)::integer * interval '1 day'
AND expired.execution_key IN (
    SELECT t.execution_key FROM scheduled_task_execution_tombstones AS t
    WHERE t.created_at < statement_timestamp() - sqlc.arg(retention_days)::integer * interval '1 day'
    ORDER BY t.created_at, t.execution_key LIMIT sqlc.arg(batch_size)::integer
    FOR UPDATE SKIP LOCKED
);
