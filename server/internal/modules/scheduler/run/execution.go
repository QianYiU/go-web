package run

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/modules/scheduler/core"
)

var (
	ErrBusy            = errors.New("execution is already leased")
	ErrOverlap         = errors.New("another run of this task is leased")
	ErrLeaseLost       = errors.New("execution lease was lost")
	ErrTerminal        = errors.New("execution already finished")
	ErrStaleDefinition = errors.New("execution definition changed, was disabled or was deleted")
	ErrMissingRun      = errors.New("execution snapshot not found")
	ErrInvalidJob      = errors.New("delivery does not match the execution snapshot")
)

var _ core.RunStore = (*Service)(nil)

func leaseMs(timeoutMs int32) int32 {
	return timeoutMs + int32(core.LeaseGrace/time.Millisecond)
}

func (s *Service) Claim(ctx context.Context, job core.Job) (core.Claim, error) {
	var claim core.Claim
	token, err := uuid.NewRandom()
	if err != nil {
		return claim, err
	}
	err = s.store.WithTx(ctx, func(q *db.Queries) error {
		task, taskErr := q.SchedulerDefinitionLock(ctx, job.TaskID)
		if taskErr != nil && !errors.Is(taskErr, pgx.ErrNoRows) {
			return taskErr
		}
		record, err := lockJobRun(ctx, q, job)
		if err != nil {
			return err
		}
		if terminal(record.Status) {
			return ErrTerminal
		}
		if taskErr != nil || !record.TaskID.Valid || task.Version != record.DefinitionVersion ||
			(task.Status != 1 && record.TriggerType != string(core.Manual)) {
			return ErrStaleDefinition
		}
		active, err := q.SchedulerRunActiveSibling(ctx, db.SchedulerRunActiveSiblingParams{TaskID: record.TaskID, ID: record.ID})
		if err != nil {
			return err
		}
		if active {
			return ErrOverlap
		}
		record, err = q.SchedulerRunClaim(ctx, db.SchedulerRunClaimParams{
			ID: record.ID, LeaseToken: text(token.String()), LeaseMs: leaseMs(task.TimeoutMs),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrBusy
		}
		if err != nil {
			return err
		}
		claim = core.Claim{Run: record, Token: token, TimeoutMs: task.TimeoutMs}
		return nil
	})
	if err != nil {
		return core.Claim{}, err
	}
	return claim, nil
}

func lockJobRun(ctx context.Context, q *db.Queries, job core.Job) (db.ScheduledTaskRun, error) {
	record, err := q.SchedulerRunLock(ctx, job.RunID)
	if errors.Is(err, pgx.ErrNoRows) {
		retained, err := q.SchedulerCoreRetained(ctx, job.ExecutionKey)
		if err != nil {
			return record, err
		}
		if retained {
			return record, core.ErrRetained
		}
		return record, ErrMissingRun
	}
	if err != nil {
		return record, err
	}
	if record.ExecutionKey != job.ExecutionKey || record.DefinitionVersion != job.DefinitionVersion ||
		(record.TaskID.Valid && record.TaskID.Int64 != job.TaskID) ||
		(record.BullJobID.Valid && record.BullJobID.String != job.JobID) ||
		(record.TriggerType == string(core.Manual)) != (job.TriggerType == core.Manual) {
		return record, ErrInvalidJob
	}
	return record, nil
}

func (s *Service) Heartbeat(ctx context.Context, claim core.Claim) error {
	if claim.Token == uuid.Nil || claim.TimeoutMs < 1000 || claim.TimeoutMs > 3600000 {
		return ErrLeaseLost
	}
	return s.store.WithTx(ctx, func(q *db.Queries) error {
		if _, err := q.SchedulerRunLock(ctx, claim.Run.ID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrLeaseLost
			}
			return err
		}
		n, err := q.SchedulerRunHeartbeat(ctx, db.SchedulerRunHeartbeatParams{
			ID: claim.Run.ID, LeaseToken: text(claim.Token.String()), LeaseMs: leaseMs(claim.TimeoutMs),
		})
		if err == nil && n != 1 {
			return ErrLeaseLost
		}
		return err
	})
}

func (s *Service) Finish(ctx context.Context, claim core.Claim, outcome core.Outcome) error {
	if claim.Token == uuid.Nil {
		return ErrLeaseLost
	}
	if !terminal(outcome.Status) {
		return errors.New("execution outcome must be terminal")
	}
	return s.store.WithTx(ctx, func(q *db.Queries) error {
		// Definition edits, claims, skips and finishes lock task before run.
		if _, err := q.SchedulerDefinitionLock(ctx, claim.Run.TaskID.Int64); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if _, err := q.SchedulerRunLock(ctx, claim.Run.ID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrLeaseLost
			}
			return err
		}
		record, err := q.SchedulerRunFinish(ctx, db.SchedulerRunFinishParams{
			ID: claim.Run.ID, LeaseToken: text(claim.Token.String()), Status: outcome.Status,
			Output: limitedOutput(outcome.Output), ErrorMessage: text(truncateUTF8(outcome.ErrorMessage, 4000)),
			ErrorStack: text(truncateUTF8(outcome.ErrorStack, core.MaxStackLength)), SkipReason: text(truncateUTF8(outcome.SkipReason, 100)),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrLeaseLost
		}
		if err != nil {
			return err
		}
		if err := tombstone(ctx, q, record); err != nil {
			return err
		}
		return markTask(ctx, q, record)
	})
}

func (s *Service) Skip(ctx context.Context, job core.Job, reason string) error {
	return s.store.WithTx(ctx, func(q *db.Queries) error {
		if _, err := q.SchedulerDefinitionLock(ctx, job.TaskID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		record, err := lockJobRun(ctx, q, job)
		if errors.Is(err, core.ErrRetained) {
			return nil
		}
		if err != nil {
			return err
		}
		if terminal(record.Status) {
			return nil
		}
		record, err = q.SchedulerRunSkip(ctx, db.SchedulerRunSkipParams{ID: record.ID, Reason: text(truncateUTF8(reason, 100))})
		if errors.Is(err, pgx.ErrNoRows) {
			// A busy advisory lock can belong to an edit. If the conditional
			// update found no live sibling, leave this delivery for recovery.
			if reason == "OVERLAP" {
				return nil
			}
			return ErrBusy
		}
		if err != nil {
			return err
		}
		if err = tombstone(ctx, q, record); err != nil {
			return err
		}
		return markTask(ctx, q, record)
	})
}

func markTask(ctx context.Context, q *db.Queries, record db.ScheduledTaskRun) error {
	if !record.TaskID.Valid {
		return nil
	}
	return q.SchedulerRunMarkTask(ctx, db.SchedulerRunMarkTaskParams{
		TaskID: record.TaskID.Int64, Version: record.DefinitionVersion, Status: text(record.Status), FinishedAt: record.FinishedAt,
	})
}

// Recoverable returns the next candidates ordered by most recent recovery
// attempt. Record each delivery attempt via TouchRecoveryAttempt so later
// scans progress even when the first page still contains eligible runs.
func (s *Service) Recoverable(ctx context.Context, limit int32) ([]core.Job, error) {
	if limit < 1 || limit > 100 {
		return nil, errors.New("recovery limit must be between 1 and 100")
	}
	rows, err := s.store.Queries().SchedulerRunRecoverable(ctx, limit)
	if err != nil {
		return nil, err
	}
	jobs := make([]core.Job, 0, len(rows))
	for _, r := range rows {
		trigger := core.Recovery
		if r.TriggerType == string(core.Manual) {
			trigger = core.Manual
		}
		jobID := r.BullJobID.String
		if !r.BullJobID.Valid {
			jobID = core.JobID(r.ExecutionKey)
		}
		at := r.CreatedAt.Time
		if r.ScheduledAt.Valid {
			at = r.ScheduledAt.Time
		}
		jobs = append(jobs, core.Job{
			TaskID: r.TaskID.Int64, RunID: r.ID, DefinitionVersion: r.DefinitionVersion,
			ExecutionKey: r.ExecutionKey, JobID: jobID, TriggerType: trigger, TriggeredBy: r.TriggeredBy.Int64,
			ScheduledAt: at.UTC().Format("2006-01-02T15:04:05.000Z"),
		})
	}
	return jobs, nil
}

func (s *Service) TouchRecoveryAttempt(ctx context.Context, id int64) error {
	return s.store.Queries().SchedulerRunTouchRecovery(ctx, id)
}

func text(value string) pgtype.Text { return pgtype.Text{String: value, Valid: value != ""} }
