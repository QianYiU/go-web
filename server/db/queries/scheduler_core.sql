-- name: SchedulerCoreOutbox :execrows
INSERT INTO scheduled_task_outbox (id, task_id, task_version, event_key, operation, payload)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (event_key) DO NOTHING;

-- name: SchedulerCoreQueueRun :one
INSERT INTO scheduled_task_runs (
    id, task_id, task_name, handler_key, parameters, trigger_type, status,
    execution_key, definition_version, scheduled_at, bull_job_id, triggered_by
) VALUES ($1, $2, $3, $4, $5, $6, 'QUEUED', $7, $8, $9, $10, $11)
ON CONFLICT (execution_key) DO NOTHING
RETURNING *;

-- name: SchedulerCoreFindRun :one
SELECT * FROM scheduled_task_runs WHERE execution_key = $1;

-- name: SchedulerCoreRetained :one
SELECT EXISTS(SELECT 1 FROM scheduled_task_execution_tombstones WHERE execution_key = $1)::boolean;
