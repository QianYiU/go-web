package worker

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/modules/scheduler/core"
)

const cleanBatchSize = 500

// Both dispatch and reconcile run under core.DispatchLock. Only claim the
// event about to be sent, so a crash leaves the rest immediately available.
func (w *Worker) dispatch(ctx context.Context) error {
	q := w.store.Queries()
	ids, err := q.SchedulerWorkerEvents(ctx, core.DispatchBatchSize)
	if err != nil {
		return err
	}
	var result error
	for _, id := range ids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		event, err := q.SchedulerWorkerClaim(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		err = w.apply(ctx, event)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil {
			if err = q.SchedulerWorkerAck(ctx, db.SchedulerWorkerAckParams{ID: id, AttemptCount: event.AttemptCount}); err != nil {
				return err
			}
			continue
		}
		result = errors.Join(result, err)
		slog.Warn("scheduler outbox delivery failed", "event_id", id, "attempt", event.AttemptCount)
		message := "scheduled task definition synchronization failed"
		if event.Operation == string(core.Enqueue) {
			message = "scheduled task delivery failed"
		}
		err = q.SchedulerWorkerRetry(ctx, db.SchedulerWorkerRetryParams{
			ID: id, AttemptCount: event.AttemptCount,
			DelaySeconds: min(int32(300), 5<<min(6, max(0, event.AttemptCount-1))),
			LastError:    pgtype.Text{String: message, Valid: true},
		})
		if err != nil {
			return err
		}
	}
	return result
}

func (w *Worker) apply(ctx context.Context, event db.ScheduledTaskOutbox) error {
	switch core.Operation(event.Operation) {
	case core.Upsert, core.Remove:
		// PostgreSQL owns the schedule. Re-read current status under a row
		// lock instead of allowing an earlier payload to replace a new one.
		return w.syncDefinition(ctx, event.TaskID, event.TaskVersion)
	case core.Enqueue:
		var job core.Job
		if json.Unmarshal(event.Payload, &job) != nil || !validJob(job) || job.TaskID != event.TaskID || job.DefinitionVersion != event.TaskVersion || "enqueue:"+job.ExecutionKey != event.EventKey {
			return errors.New("invalid scheduler outbox payload")
		}
		record, err := w.store.Queries().SchedulerCoreFindRun(ctx, job.ExecutionKey)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if record.Status != "QUEUED" {
			return nil
		}
		if record.ID != job.RunID {
			return errors.New("scheduler outbox run mismatch")
		}
		return w.enqueue(ctx, job)
	default:
		return errors.New("unknown scheduler outbox operation")
	}
}

func (w *Worker) enqueue(ctx context.Context, job core.Job) error {
	payload, err := json.Marshal(job)
	if err != nil {
		return err
	}
	// Retry decisions live in PostgreSQL. Asynq's default task timeout is
	// shorter than the maximum allowed handler timeout of one hour.
	_, err = w.jobs.Enqueue(ctx, core.QueueName, core.ExecuteTask, payload,
		asynq.TaskID(job.JobID), asynq.MaxRetry(0), asynq.Timeout(time.Hour+time.Minute))
	if errors.Is(err, asynq.ErrTaskIDConflict) {
		return nil
	}
	return err
}

func (w *Worker) reconcile(ctx context.Context) error {
	q := w.store.Queries()
	var result error
	page := db.SchedulerWorkerUnsyncedParams{BatchSize: 100}
	for {
		tasks, err := q.SchedulerWorkerUnsynced(ctx, page)
		if err != nil {
			return err
		}
		for _, task := range tasks {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			result = errors.Join(result, w.syncDefinition(ctx, task.ID, task.Version))
			page.AfterID = task.ID
		}
		if len(tasks) < int(page.BatchSize) {
			break
		}
	}
	jobs, err := w.runs.Recoverable(ctx, 100)
	if err != nil {
		return err
	}
	for _, job := range jobs {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err = w.restore(ctx, job)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Rotate after failures too, otherwise one bad page can starve later runs.
		result = errors.Join(result, err, w.runs.TouchRecoveryAttempt(ctx, job.RunID))
	}
	return result
}

func (w *Worker) restore(ctx context.Context, job core.Job) error {
	// Respect the outbox's database-clock backoff for unconfirmed deliveries.
	pending, err := w.store.Queries().SchedulerWorkerPendingDelivery(ctx, "enqueue:"+job.ExecutionKey)
	if err != nil || pending {
		return err
	}
	info, err := w.inspector.GetTaskInfo(w.queue, job.JobID)
	if err == nil {
		if info.State != asynq.TaskStateArchived && info.State != asynq.TaskStateCompleted {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err = w.inspector.DeleteTask(w.queue, job.JobID)
	}
	if err != nil && !errors.Is(err, asynq.ErrTaskNotFound) && !errors.Is(err, asynq.ErrQueueNotFound) {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return w.enqueue(ctx, job)
}

func (w *Worker) clean(ctx context.Context) error {
	return errors.Join(
		cleanBatches(ctx, func(batchCtx context.Context) (int64, error) {
			return w.store.Queries().SchedulerWorkerClean(batchCtx, db.SchedulerWorkerCleanParams{
				RetentionDays: w.retentionDays, BatchSize: cleanBatchSize,
			})
		}),
		cleanBatches(ctx, func(batchCtx context.Context) (int64, error) {
			return w.store.Queries().SchedulerWorkerCleanTombstones(batchCtx, db.SchedulerWorkerCleanTombstonesParams{
				RetentionDays: w.retentionDays, BatchSize: cleanBatchSize,
			})
		}),
	)
}

func cleanBatches(ctx context.Context, clean func(context.Context) (int64, error)) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	for {
		batchCtx, stop := context.WithTimeout(ctx, 5*time.Second)
		count, err := clean(batchCtx)
		stop()
		if err != nil || count < cleanBatchSize {
			return err
		}
	}
}
