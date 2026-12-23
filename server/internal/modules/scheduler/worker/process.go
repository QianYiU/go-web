package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"

	"go-web/server/internal/modules/scheduler/core"
	"go-web/server/internal/modules/scheduler/run"
	"go-web/server/internal/shared/httpx"
)

func validJob(job core.Job) bool {
	if job.TaskID <= 0 || job.RunID <= 0 || job.DefinitionVersion <= 0 || core.JobID(job.ExecutionKey) != job.JobID {
		return false
	}
	at, err := time.Parse(time.RFC3339Nano, job.ScheduledAt)
	if err != nil || at.IsZero() {
		return false
	}
	switch job.TriggerType {
	case core.Manual:
		key, err := core.ManualKey(job.TriggeredBy, job.TaskID, job.ExecutionKey[strings.LastIndexByte(job.ExecutionKey, ':')+1:])
		return err == nil && key == job.ExecutionKey
	case core.Scheduled, core.Recovery:
		key, err := core.ScheduledKey(job.TaskID, job.DefinitionVersion, at)
		return err == nil && key == job.ExecutionKey
	}
	return false
}

func (w *Worker) process(ctx context.Context, task *asynq.Task) error {
	queue, _ := asynq.GetQueueName(ctx)
	id, _ := asynq.GetTaskID(ctx)
	var job core.Job
	if queue != w.queue || json.Unmarshal(task.Payload(), &job) != nil || id != job.JobID || !validJob(job) {
		return fmt.Errorf("invalid scheduled task delivery: %w", asynq.SkipRetry)
	}
	if err := w.consume(ctx, job); err != nil {
		// Asynq persists errors in Redis. Never forward raw SQL, parameters,
		// or connection details. Recovery will recheck the persisted lease.
		slog.Warn("scheduled task delivery interrupted", "run_id", job.RunID)
		return errors.New("scheduled task delivery interrupted")
	}
	return nil
}

func (w *Worker) consume(ctx context.Context, job core.Job) error {
	entered, err := w.store.TryWithSessionLock(ctx, job.TaskID, func(ctx context.Context) error {
		claim, err := w.runs.Claim(ctx, job)
		switch {
		case err == nil:
			return w.execute(ctx, claim)
		case errors.Is(err, run.ErrTerminal), errors.Is(err, core.ErrRetained), errors.Is(err, run.ErrBusy):
			return nil
		case errors.Is(err, run.ErrOverlap):
			return w.skip(ctx, job, "OVERLAP")
		case errors.Is(err, run.ErrStaleDefinition):
			reason := "STALE_DEFINITION"
			task, err := w.store.Queries().SchedulerDefinitionFind(ctx, job.TaskID)
			switch {
			case errors.Is(err, pgx.ErrNoRows):
				reason = "TASK_NOT_FOUND"
			case err != nil:
				return err
			case task.Version == job.DefinitionVersion && task.Status != 1:
				reason = "TASK_DISABLED"
			}
			return w.skip(ctx, job, reason)
		default:
			return err
		}
	})
	if err == nil && !entered {
		return w.skip(ctx, job, "OVERLAP")
	}
	return err
}

func (w *Worker) skip(ctx context.Context, job core.Job, reason string) error {
	err := w.runs.Skip(ctx, job, reason)
	// A duplicate cannot skip a live lease.
	if errors.Is(err, run.ErrBusy) {
		return nil
	}
	return err
}

func (w *Worker) execute(lockCtx context.Context, claim core.Claim) error {
	ctx, cancel := context.WithTimeout(lockCtx, time.Duration(claim.TimeoutMs)*time.Millisecond)
	defer cancel()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	done := make(chan error, 1)
	go func() {
		err := w.heartbeat(ctx, claim)
		if err != nil {
			cancel()
		}
		done <- err
	}()
	// Keep the session lock until the handler actually exits, including its
	// cancellation cleanup. A late success must never mask a timeout.
	result := w.invoke(ctx, claim)
	timedOut := errors.Is(ctx.Err(), context.DeadlineExceeded)
	cancel()
	heartbeatErr := <-done
	if lockCtx.Err() != nil {
		return lockCtx.Err()
	}
	if heartbeatErr != nil {
		return heartbeatErr
	}
	if timedOut {
		result = core.Outcome{Status: "FAILED", ErrorMessage: fmt.Sprintf("Scheduled task timed out after %dms", claim.TimeoutMs)}
	}
	return w.runs.Finish(lockCtx, claim, result)
}

func (w *Worker) heartbeat(ctx context.Context, claim core.Claim) error {
	ticker := time.NewTicker(core.LeaseGrace / 3)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if err := w.runs.Heartbeat(ctx, claim); err != nil && ctx.Err() == nil {
				return err
			}
		}
	}
}

func (w *Worker) invoke(ctx context.Context, claim core.Claim) (result core.Outcome) {
	defer func() {
		if recover() != nil {
			result = core.Outcome{Status: "FAILED", ErrorMessage: "Scheduled task handler panicked"}
		}
	}()
	output, err := w.executor.Execute(ctx, claim)
	if err == nil {
		return core.Outcome{Status: "SUCCESS", Output: output}
	}
	message := "Scheduled task handler failed"
	var apiErr *httpx.APIError
	if errors.As(err, &apiErr) && apiErr.Code == http.StatusForbidden {
		message = "Scheduled task permission denied"
	}
	return core.Outcome{Status: "FAILED", ErrorMessage: message}
}
