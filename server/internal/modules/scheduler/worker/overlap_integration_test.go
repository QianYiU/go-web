package worker

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hibiken/asynq"

	"go-web/server/internal/db"
	"go-web/server/internal/modules/scheduler/core"
	"go-web/server/internal/modules/scheduler/definition"
	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/shared/security"
)

func TestDeliveryDuringDefinitionEdit(t *testing.T) {
	for _, tc := range []struct {
		name    string
		version int32
	}{
		{"version conflict", 2},
		{"commit", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setup(t)
			ctx := t.Context()
			var calls atomic.Int32
			w := f.worker(t, func(context.Context, core.Claim) (json.RawMessage, error) {
				calls.Add(1)
				return nil, nil
			})
			job := f.manual(t, w)
			check(t, w.dispatch(ctx))

			// Hold the row so the editor acquires the advisory lock first.
			// Wait for both transactions to queue before letting the edit finish.
			blocker, err := f.pool.Begin(ctx)
			check(t, err)
			defer blocker.Rollback(ctx)
			_, err = db.New(blocker).SchedulerDefinitionLock(ctx, f.task)
			check(t, err)
			edited := make(chan error, 1)
			go func() {
				_, err := definition.New(w.store, &f.ids).Update(ctx, security.Actor{}, f.task,
					definition.Patch{ExpectedVersion: tc.version})
				edited <- err
			}()
			waitForLock := func(depth int) {
				t.Helper()
				eventually(t, func() bool {
					var ready bool
					err := blocker.QueryRow(ctx, `WITH RECURSIVE waiting(pid, depth) AS (
					    SELECT pg_backend_pid(), 0
					    UNION ALL
					    SELECT l.pid, w.depth+1 FROM waiting w JOIN pg_locks l
					    ON NOT l.granted AND w.pid=ANY(pg_blocking_pids(l.pid))
					    WHERE w.depth < $1
					) SELECT EXISTS(SELECT FROM waiting WHERE depth=$1)`, depth).Scan(&ready)
					check(t, err)
					return ready
				})
			}
			waitForLock(1)
			start(t, w)
			waitForLock(2)
			check(t, blocker.Rollback(ctx))
			err = <-edited
			eventually(t, func() bool {
				_, err := w.inspector.GetTaskInfo(w.queue, job.JobID)
				return errors.Is(err, asynq.ErrTaskNotFound) || errors.Is(err, asynq.ErrQueueNotFound)
			})
			if tc.version == 1 {
				check(t, err)
				f.assert(t, "status='SKIPPED' AND skip_reason='DEFINITION_REPLACED' FROM scheduled_task_runs")
				if calls.Load() != 0 {
					t.Fatal("obsolete execution reached handler")
				}
				return
			}
			var conflict *httpx.APIError
			if !errors.As(err, &conflict) || conflict.Code != 409 {
				t.Fatalf("expected version conflict, got %v", err)
			}
			f.assert(t, "status='QUEUED' AND attempt_count=0 AND skip_reason IS NULL FROM scheduled_task_runs")
			f.assert(t, "last_run_status IS NULL AND version=1 FROM scheduled_tasks")
			f.assert(t, "count(*)=0 FROM scheduled_task_execution_tombstones")
			check(t, w.reconcile(ctx))
			eventually(t, func() bool {
				r, err := w.store.Queries().SchedulerRunFind(ctx, job.RunID)
				return err == nil && r.Status == "SUCCESS" && r.AttemptCount == 1 &&
					r.ExecutionKey == job.ExecutionKey && r.BullJobID.String == job.JobID
			})
			if calls.Load() != 1 {
				t.Fatal(calls.Load())
			}
		})
	}
}

func TestOverlapRequiresLiveSibling(t *testing.T) {
	f := setup(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	w := f.worker(t, func(context.Context, core.Claim) (json.RawMessage, error) {
		t.Error("execution without both lock and lease")
		return nil, nil
	})
	job := f.manual(t, w)
	_, err := w.runs.Claim(ctx, job)
	check(t, err)
	// The session lock was lost, but the live lease still fences a second run.
	other := f.manual(t, w)
	check(t, w.consume(ctx, other))
	f.assert(t, "status='SKIPPED' AND skip_reason='OVERLAP' FROM scheduled_task_runs WHERE id=$1", other.RunID)
	// A handler can also be unwinding after lease expiry while holding the lock.
	queued := f.manual(t, w)
	f.exec(t, "UPDATE scheduled_task_runs SET lease_expires_at=now()-interval '1 second' WHERE id=$1", job.RunID)
	check(t, w.store.WithSessionLock(ctx, f.task, func(ctx context.Context) error {
		return errors.Join(w.consume(ctx, job), w.consume(ctx, queued))
	}))
	f.assert(t, "status='RUNNING' AND attempt_count=1 FROM scheduled_task_runs WHERE id=$1", job.RunID)
	f.assert(t, "status='QUEUED' AND attempt_count=0 FROM scheduled_task_runs WHERE id=$1", queued.RunID)
	f.assert(t, "count(*)=1 FROM scheduled_task_execution_tombstones")
}
