package worker

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/modules/scheduler/core"
)

// Each task commits independently. Two workers may observe the same due ID,
// but only the owner of its locked and still due row can move the cursor.
func (w *Worker) schedule(ctx context.Context) error {
	ids, err := w.store.Queries().SchedulerWorkerDue(ctx, 100)
	if err != nil {
		return err
	}
	var result error
	for _, id := range ids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err = w.store.WithTxScope(ctx, pgx.TxOptions{}, func(q *db.Queries, tx pgx.Tx) error {
			task, err := q.SchedulerWorkerLockDue(ctx, id)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			schedule, err := core.ParseSchedule(task.CronExpression, task.Timezone)
			if err != nil {
				return err
			}
			exists, err := occurrenceExists(ctx, q, task, schedule)
			if err != nil {
				return err
			}
			if !exists {
				if _, err = w.writer.QueueScheduled(ctx, tx, task, task.NextRunAt.Time); err != nil {
					return err
				}
			}
			return setNext(ctx, q, task, schedule)
		})
		result = errors.Join(result, err)
	}
	return result
}

// A restored cursor may name either copy of a restricted local time.
// Check both instants in one snapshot, including runs cleaned to tombstones.
func occurrenceExists(ctx context.Context, q *db.Queries, task db.ScheduledTask, schedule *core.Schedule) (bool, error) {
	at := task.NextRunAt.Time
	key, err := core.ScheduledKey(task.ID, task.Version, at)
	if err != nil {
		return false, err
	}
	keys := []string{key}
	if other, _ := schedule.RepeatedTime(at); !other.IsZero() {
		key, err := core.ScheduledKey(task.ID, task.Version, other)
		if err != nil {
			return false, err
		}
		keys = append(keys, key)
	}
	return q.SchedulerWorkerOccurrenceExists(ctx, keys)
}

// Keep one occurrence at its original planned instant after downtime.
// Calculate the next future instant from PostgreSQL time to avoid a replay storm.
func setNext(ctx context.Context, q *db.Queries, task db.ScheduledTask, schedule *core.Schedule) error {
	now, err := q.SchedulerDefinitionNow(ctx)
	if err != nil {
		return err
	}
	at, err := schedule.Next(now.Time)
	if errors.Is(err, core.ErrSearchLimit) {
		// Only a locked due occurrence can enter this state. Commit its
		// snapshot and let reconciliation retry the missing cursor quietly.
		if task.NextRunAt.Valid {
			return q.SchedulerWorkerDeferNext(ctx, db.SchedulerWorkerDeferNextParams{ID: task.ID, Version: task.Version})
		}
		if task.SyncStatus == "FAILED" {
			return nil
		}
	}
	if err != nil {
		return err
	}
	return q.SchedulerWorkerSync(ctx, db.SchedulerWorkerSyncParams{
		ID: task.ID, Version: task.Version, NextRunAt: pgtype.Timestamptz{Time: at, Valid: true},
	})
}

func (w *Worker) syncDefinition(ctx context.Context, id int64, version int32) error {
	return w.store.WithTx(ctx, func(q *db.Queries) error {
		task, err := q.SchedulerDefinitionLock(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if task.Version != version {
			return nil
		}
		// Replaying a definition event must never move an existing cursor,
		// even if the occurrence is already overdue.
		if (task.Status == 1) == task.NextRunAt.Valid {
			if task.SyncStatus == "SYNCED" {
				return nil
			}
			return q.SchedulerWorkerSync(ctx, db.SchedulerWorkerSyncParams{ID: id, Version: version, NextRunAt: task.NextRunAt})
		}
		if task.Status != 1 {
			return q.SchedulerWorkerSync(ctx, db.SchedulerWorkerSyncParams{ID: id, Version: version})
		}
		schedule, err := core.ParseSchedule(task.CronExpression, task.Timezone)
		if err != nil {
			return err
		}
		return setNext(ctx, q, task, schedule)
	})
}
