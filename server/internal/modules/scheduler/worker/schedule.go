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
			key, err := core.ScheduledKey(id, task.Version, task.NextRunAt.Time)
			if err != nil {
				return err
			}
			// A restored old cursor may point at a run whose details were
			// already cleaned. Advance it without attempting to recreate it.
			retained, err := q.SchedulerCoreRetained(ctx, key)
			if err != nil {
				return err
			}
			if !retained {
				if _, err = w.writer.QueueScheduled(ctx, tx, task, task.NextRunAt.Time); err != nil {
					return err
				}
			}
			return setNext(ctx, q, task)
		})
		result = errors.Join(result, err)
	}
	return result
}

// Keep one occurrence at its original planned instant after downtime.
// Calculate the next future instant from PostgreSQL time to avoid a replay storm.
func setNext(ctx context.Context, q *db.Queries, task db.ScheduledTask) error {
	var next pgtype.Timestamptz
	if task.Status == 1 {
		schedule, err := core.ParseSchedule(task.CronExpression, task.Timezone)
		if err != nil {
			return err
		}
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
		next = pgtype.Timestamptz{Time: at, Valid: true}
	}
	return q.SchedulerWorkerSync(ctx, db.SchedulerWorkerSyncParams{ID: task.ID, Version: task.Version, NextRunAt: next})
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
		return setNext(ctx, q, task)
	})
}
