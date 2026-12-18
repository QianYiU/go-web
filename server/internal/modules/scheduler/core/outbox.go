package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
)

var ErrRetained = errors.New("execution already completed and archived")

// Writer only operates on the caller's transaction. Return any error to
// WithTxScope so the definition, run, and outbox changes roll back together.
type Writer struct{ IDs IDs }

func (w Writer) emit(ctx context.Context, q *db.Queries, id int64, version int32, key string, op Operation, event any) error {
	payload, err := json.Marshal(event)
	if err != nil {
		return err
	}
	eventID, err := w.IDs.NextID()
	if err != nil {
		return err
	}
	_, err = q.SchedulerCoreOutbox(ctx, db.SchedulerCoreOutboxParams{
		ID: eventID, TaskID: id, TaskVersion: version, EventKey: key, Operation: string(op), Payload: payload,
	})
	return err
}

func (w Writer) DefinitionChanged(ctx context.Context, tx pgx.Tx, task db.ScheduledTask, op Operation) error {
	if task.ID <= 0 || task.Version <= 0 || (op != Upsert && op != Remove) {
		return errors.New("invalid definition event")
	}
	event := DefinitionEvent{TaskID: task.ID, Version: task.Version}
	if op == Upsert {
		if _, err := ParseSchedule(task.CronExpression, task.Timezone); err != nil {
			return err
		}
		event.CronExpression, event.Timezone = task.CronExpression, task.Timezone
	}
	key := fmt.Sprintf("definition:%d:v%d:%s", task.ID, task.Version, op)
	return w.emit(ctx, db.New(tx), task.ID, task.Version, key, op, event)
}

func (w Writer) QueueManual(ctx context.Context, tx pgx.Tx, task db.ScheduledTask, actor int64, key string, at time.Time) (db.ScheduledTaskRun, error) {
	executionKey, err := ManualKey(actor, task.ID, key)
	if err != nil {
		return db.ScheduledTaskRun{}, err
	}
	return w.queue(ctx, tx, task, Manual, executionKey, actor, at)
}

func (w Writer) QueueScheduled(ctx context.Context, tx pgx.Tx, task db.ScheduledTask, at time.Time) (db.ScheduledTaskRun, error) {
	key, err := ScheduledKey(task.ID, task.Version, at)
	if err != nil {
		return db.ScheduledTaskRun{}, err
	}
	if task.Status != 1 {
		return db.ScheduledTaskRun{}, errors.New("scheduled task is disabled")
	}
	return w.queue(ctx, tx, task, Scheduled, key, 0, at)
}

// Callers authorize and lock the current definition before taking the snapshot.
// A repeated execution returns the original run, never a fresh delivery event.
func (w Writer) queue(ctx context.Context, tx pgx.Tx, task db.ScheduledTask, trigger Trigger, key string, actor int64, at time.Time) (db.ScheduledTaskRun, error) {
	var zero db.ScheduledTaskRun
	if task.Version <= 0 || at.IsZero() {
		return zero, errors.New("missing task version or execution time")
	}
	q := db.New(tx)
	existing, err := q.SchedulerCoreFindRun(ctx, key)
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return zero, err
	}
	params, err := Parameters(task.HandlerKey, task.Parameters)
	if err != nil {
		return zero, err
	}
	id, err := w.IDs.NextID()
	if err != nil {
		return zero, err
	}
	jobID := JobID(key)
	at = at.UTC().Truncate(time.Millisecond)
	run, err := q.SchedulerCoreQueueRun(ctx, db.SchedulerCoreQueueRunParams{
		ID: id, TaskID: pgtype.Int8{Int64: task.ID, Valid: true}, TaskName: task.Name, HandlerKey: task.HandlerKey,
		Parameters: params, TriggerType: string(trigger), ExecutionKey: key, DefinitionVersion: task.Version,
		ScheduledAt: pgtype.Timestamptz{Time: at, Valid: true}, BullJobID: pgtype.Text{String: jobID, Valid: true},
		TriggeredBy: pgtype.Int8{Int64: actor, Valid: actor > 0},
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return q.SchedulerCoreFindRun(ctx, key)
	}
	if err != nil {
		return zero, err
	}
	// Check after winning the unique key, including when INSERT waited for
	// a concurrent cleanup to commit its tombstone and delete the old run.
	retained, err := q.SchedulerCoreRetained(ctx, key)
	if err != nil {
		return zero, err
	}
	if retained {
		return zero, ErrRetained
	}
	job := Job{TaskID: task.ID, DefinitionVersion: task.Version, ExecutionKey: key, RunID: id,
		TriggerType: trigger, TriggeredBy: actor, JobID: jobID, ScheduledAt: at.Format("2006-01-02T15:04:05.000Z")}
	if err = w.emit(ctx, q, task.ID, task.Version, "enqueue:"+key, Enqueue, job); err != nil {
		return zero, err
	}
	return run, nil
}
