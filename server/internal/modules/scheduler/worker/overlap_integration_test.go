package worker

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"

	"go-web/server/internal/db"
	"go-web/server/internal/modules/scheduler/core"
	"go-web/server/internal/modules/scheduler/definition"
	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/shared/security"
)

func waitForLock(t *testing.T, blocker pgx.Tx, depth int) {
	ctx := t.Context()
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
			waitForLock(t, blocker, 1)
			start(t, w)
			waitForLock(t, blocker, 2)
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

func TestDefinitionEditWaitsForHeartbeat(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	f.useClock(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	w := f.worker(t, nil)
	job := f.manual(t, w)
	claim, err := w.runs.Claim(ctx, job)
	check(t, err)
	expires := claim.Run.LeaseExpiresAt.Time

	// Renew just before expiry but keep the heartbeat transaction open.
	// Other sessions will see the old, expired lease when the editor starts.
	f.exec(t, "UPDATE test_clock SET at=$1", expires.Add(-time.Second))
	heartbeat, err := f.pool.Begin(ctx)
	check(t, err)
	defer heartbeat.Rollback(ctx)
	q := db.New(heartbeat)
	_, err = q.SchedulerRunLock(ctx, job.RunID)
	check(t, err)
	n, err := q.SchedulerRunHeartbeat(ctx, db.SchedulerRunHeartbeatParams{
		ID: job.RunID, LeaseToken: claim.Run.LeaseToken, LeaseMs: 60000,
	})
	check(t, err)
	if n != 1 {
		t.Fatal("expected heartbeat to renew the lease")
	}
	f.exec(t, "UPDATE test_clock SET at=$1", expires)
	f.assert(t, "lease_expires_at<=clock_timestamp() FROM scheduled_task_runs")
	svc := definition.New(w.store, &f.ids)
	edit := func() error {
		_, err := svc.Update(ctx, security.Actor{}, f.task, definition.Patch{ExpectedVersion: 1})
		return err
	}
	done := make(chan error, 1)
	go func() { done <- edit() }()
	waitForLock(t, heartbeat, 1)
	check(t, heartbeat.Commit(ctx))
	var conflict *httpx.APIError
	if err = <-done; !errors.As(err, &conflict) || conflict.Code != 409 {
		t.Fatalf("expected conflict after heartbeat committed, got %v", err)
	}
	f.assert(t, "status='RUNNING' AND lease_expires_at>clock_timestamp() FROM scheduled_task_runs")
	f.assert(t, "version=1 FROM scheduled_tasks")
	f.assert(t, "count(*)=0 FROM scheduled_task_execution_tombstones")

	// Once the renewed lease really expires, the same edit can supersede it.
	f.exec(t, "UPDATE test_clock SET at=(SELECT lease_expires_at FROM scheduled_task_runs)")
	check(t, edit())
	f.assert(t, "status='SKIPPED' AND skip_reason='DEFINITION_REPLACED' AND lease_token IS NULL FROM scheduled_task_runs")
	f.assert(t, "version=2 FROM scheduled_tasks")
	f.assert(t, "count(*)=1 FROM scheduled_task_execution_tombstones")
}
