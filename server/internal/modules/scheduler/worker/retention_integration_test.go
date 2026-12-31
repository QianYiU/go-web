package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"go-web/server/internal/db"
	"go-web/server/internal/modules/scheduler/core"
)

func TestDeletionRenewsExecutionProtection(t *testing.T) {
	for _, mode := range []string{"single", "batch"} {
		t.Run(mode, func(t *testing.T) {
			f := setup(t)
			ctx := t.Context()
			f.useClock(t, time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC))
			calls := 0
			w := f.worker(t, func(context.Context, core.Claim) (json.RawMessage, error) {
				calls++
				return nil, nil
			})
			at := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
			f.exec(t, "UPDATE scheduled_tasks SET next_run_at=$1", at)
			check(t, w.schedule(ctx))
			key, err := core.ScheduledKey(f.task, 1, at)
			check(t, err)
			job := f.job(t, key)
			check(t, w.consume(ctx, job))
			f.exec(t, `UPDATE scheduled_task_runs SET created_at=clock_timestamp()-interval '31 days', finished_at=clock_timestamp()-interval '31 days';
			    UPDATE scheduled_task_outbox SET status='SYNCED', synced_at=clock_timestamp()-interval '31 days';
			    UPDATE scheduled_task_execution_tombstones SET created_at=clock_timestamp()-interval '31 days',
			        completed_at=clock_timestamp()-interval '31 days 1 second'`)
			remove := func() error {
				if mode == "single" {
					return w.runs.Delete(ctx, job.RunID)
				}
				n, err := w.runs.DeleteOlderThan(ctx, 30, 5*time.Second)
				if err == nil && n != 1 {
					return fmt.Errorf("deleted %d records, want 1", n)
				}
				return err
			}

			f.exec(t, `CREATE FUNCTION guard_delete() RETURNS trigger LANGUAGE plpgsql AS $$
			    BEGIN RAISE EXCEPTION 'rollback deletion'; END $$;
			    CREATE TRIGGER guard_delete AFTER DELETE ON scheduled_task_runs FOR EACH ROW EXECUTE FUNCTION guard_delete()`)
			if err := remove(); err == nil {
				t.Fatal("expected deletion to fail")
			}
			f.assert(t, "count(*)=1 FROM scheduled_task_runs")
			f.assert(t, "created_at=clock_timestamp()-interval '31 days' FROM scheduled_task_execution_tombstones")

			// Pause just before commit while the deletion owns the tombstone.
			f.exec(t, `CREATE OR REPLACE FUNCTION guard_delete() RETURNS trigger LANGUAGE plpgsql AS $$
			    BEGIN PERFORM pg_advisory_xact_lock(OLD.task_id); RETURN OLD; END $$`)
			blocker, err := f.pool.Begin(ctx)
			check(t, err)
			defer blocker.Rollback(ctx)
			_, err = blocker.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", f.task)
			check(t, err)
			done := make(chan error, 1)
			go func() { done <- remove() }()
			eventually(t, func() bool {
				var blocked bool
				check(t, blocker.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pg_locks WHERE locktype='advisory'
				    AND NOT granted AND pg_backend_pid()=ANY(pg_blocking_pids(pid)))`).Scan(&blocked))
				return blocked
			})
			cleanCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			n, err := w.store.Queries().SchedulerWorkerCleanTombstones(cleanCtx,
				db.SchedulerWorkerCleanTombstonesParams{RetentionDays: 30, BatchSize: 10})
			check(t, blocker.Rollback(ctx))
			check(t, <-done)
			check(t, err)
			if n != 0 {
				t.Fatal("concurrent cleanup removed a locked tombstone")
			}
			check(t, w.clean(ctx))
			f.assert(t, `run_id=$1 AND terminal_status='SUCCESS' AND completed_at=clock_timestamp()-interval '31 days 1 second'
			    AND created_at=clock_timestamp() FROM scheduled_task_execution_tombstones WHERE execution_key=$2`, job.RunID, key)

			// A restored cursor must advance even after the event itself expired.
			f.exec(t, "UPDATE scheduled_tasks SET next_run_at=$1", at)
			check(t, w.schedule(ctx))
			f.assert(t, "next_run_at>clock_timestamp() FROM scheduled_tasks")
			f.assert(t, "count(*)=0 FROM scheduled_task_runs")
			f.assert(t, "count(*)=0 FROM scheduled_task_outbox")
			f.exec(t, "UPDATE test_clock SET at=at+interval '30 days'")
			check(t, w.consume(ctx, job))
			check(t, w.clean(ctx))
			f.assert(t, "count(*)=1 FROM scheduled_task_execution_tombstones")
			f.exec(t, "UPDATE test_clock SET at=at+interval '1 microsecond'")
			check(t, w.clean(ctx))
			f.assert(t, "count(*)=0 FROM scheduled_task_execution_tombstones")
			if calls != 1 {
				t.Fatal(calls)
			}
		})
	}
}
