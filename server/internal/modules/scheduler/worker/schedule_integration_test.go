package worker

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"go-web/server/internal/db"
	"go-web/server/internal/modules/scheduler/core"
)

// Shadow only the two scheduler clocks in the fixture's private schema.
// Use fresh connections so no cached statement resolves to the original clock.
func (f *fixture) useClock(t *testing.T, at time.Time) {
	t.Helper()
	f.exec(t, `CREATE TABLE test_clock (at timestamptz NOT NULL);
	    CREATE FUNCTION statement_timestamp() RETURNS timestamptz LANGUAGE sql STABLE AS $$ SELECT at FROM test_clock $$;
	    CREATE FUNCTION clock_timestamp() RETURNS timestamptz LANGUAGE sql VOLATILE AS $$ SELECT at FROM test_clock $$`)
	f.exec(t, "INSERT INTO test_clock VALUES ($1)", at)
	cfg := f.pool.Config()
	cfg.ConnConfig.RuntimeParams["search_path"] += ",pg_catalog"
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	check(t, err)
	t.Cleanup(pool.Close)
	f.pool = pool
	f.assert(t, "statement_timestamp()=$1 AND clock_timestamp()=$1", at)
}

func TestCatchUpInsideRepeatedHour(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	at := time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC)
	f.useClock(t, at.Add(40*time.Minute))
	f.exec(t, `UPDATE scheduled_tasks SET cron_expression='30 1 * * *', timezone='America/New_York',
	    sync_status='SYNCED', next_run_at=$1`, at)
	calls := 0
	w := f.worker(t, func(context.Context, core.Claim) (json.RawMessage, error) {
		calls++
		return nil, nil
	})
	check(t, w.schedule(ctx))
	key, err := core.ScheduledKey(f.task, 1, at)
	check(t, err)
	check(t, w.consume(ctx, f.job(t, key)))
	f.exec(t, "UPDATE test_clock SET at='2026-11-01 06:30:01+00'")
	check(t, w.schedule(ctx))
	f.assert(t, "count(*)=1 AND min(status)='SUCCESS' AND min(scheduled_at)=$1 FROM scheduled_task_runs", at)
	f.assert(t, "count(*)=1 FROM scheduled_task_outbox WHERE operation='ENQUEUE'")
	f.assert(t, "next_run_at='2026-11-02 06:30:00+00' FROM scheduled_tasks")
	if calls != 1 {
		t.Fatal(calls)
	}
}

func TestPersistedSecondFoldCursor(t *testing.T) {
	newYork := time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC)
	lordHowe := time.Date(2026, 4, 4, 14, 45, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, zone, expression, firstState string
		first                              time.Time
		fold                               time.Duration
		wantSecond                         bool
	}{
		{"completed", "America/New_York", "30 1 * * *", "completed", newYork, time.Hour, false},
		{"queued", "America/New_York", "30 1 * * *", "queued", newYork, time.Hour, false},
		{"archived", "America/New_York", "30 1 * * *", "archived", newYork, time.Hour, false},
		{"half hour", "Australia/Lord_Howe", "45 1 * * *", "completed", lordHowe, 30 * time.Minute, false},
		{"hourly", "America/New_York", "30 * * * *", "completed", newYork, time.Hour, true},
		{"first missing", "America/New_York", "30 1 * * *", "missing", newYork, time.Hour, true},
		{"new version", "America/New_York", "30 1 * * *", "old version", newYork, time.Hour, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setup(t)
			ctx := t.Context()
			f.useClock(t, tc.first)
			f.exec(t, `UPDATE scheduled_tasks SET cron_expression=$1, timezone=$2,
			    sync_status='SYNCED', next_run_at=$3`, tc.expression, tc.zone, tc.first)
			calls := 0
			execute := func(context.Context, core.Claim) (json.RawMessage, error) {
				calls++
				return nil, nil
			}
			version := int32(1)
			if tc.firstState != "missing" {
				w := f.worker(t, execute)
				check(t, w.schedule(ctx))
				key, err := core.ScheduledKey(f.task, version, tc.first)
				check(t, err)
				job := f.job(t, key)
				if tc.firstState != "queued" {
					check(t, w.consume(ctx, job))
				}
				if tc.firstState == "archived" {
					check(t, w.runs.Delete(ctx, job.RunID))
				}
				if tc.firstState == "old version" {
					version++
				}
			}
			// An older worker could have stored the second instant before restart.
			second := tc.first.Add(tc.fold)
			f.exec(t, "UPDATE scheduled_tasks SET next_run_at=$1, version=$2", second, version)
			f.exec(t, "UPDATE test_clock SET at=$1", second.Add(time.Second))
			restarted := f.worker(t, execute)
			check(t, restarted.reconcile(ctx))
			check(t, restarted.schedule(ctx))
			f.assert(t, "next_run_at>$1 AND sync_status='SYNCED' FROM scheduled_tasks", second)
			key, err := core.ScheduledKey(f.task, version, second)
			check(t, err)
			f.assert(t, "EXISTS(SELECT FROM scheduled_task_runs WHERE execution_key=$1)=$2", key, tc.wantSecond)
			f.assert(t, "EXISTS(SELECT FROM scheduled_task_outbox WHERE event_key=$1)=$2", "enqueue:"+key, tc.wantSecond)
			wantCalls := calls
			if tc.wantSecond {
				wantCalls++
				check(t, restarted.consume(ctx, f.job(t, key)))
			}
			if calls != wantCalls {
				t.Fatalf("got %d calls, want %d", calls, wantCalls)
			}
		})
	}
}

func TestEarlierCursorAfterSecondFoldCatchUp(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	first := time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC)
	second := first.Add(time.Hour)
	f.useClock(t, second.Add(time.Second))
	f.exec(t, `UPDATE scheduled_tasks SET cron_expression='30 1 * * *', timezone='America/New_York',
	    sync_status='SYNCED', next_run_at=$1`, second)
	w := f.worker(t, func(context.Context, core.Claim) (json.RawMessage, error) { return nil, nil })
	check(t, w.schedule(ctx))
	key, err := core.ScheduledKey(f.task, 1, second)
	check(t, err)
	job := f.job(t, key)
	check(t, w.consume(ctx, job))
	f.assert(t, "status='SUCCESS' AND scheduled_at=$1 FROM scheduled_task_runs", second)

	// Restore an even older cursor, first with the run present and then
	// with only the tombstone left. Neither may create a first-copy run.
	restore := func() {
		t.Helper()
		f.exec(t, "UPDATE scheduled_tasks SET next_run_at=$1", first)
		check(t, w.schedule(ctx))
		f.assert(t, "next_run_at='2026-11-02 06:30:00+00' FROM scheduled_tasks")
		f.assert(t, "count(*)=0 FROM scheduled_task_runs WHERE scheduled_at=$1", first)
		f.assert(t, "count(*)=1 FROM scheduled_task_outbox WHERE operation='ENQUEUE'")
	}
	restore()
	check(t, w.runs.Delete(ctx, job.RunID))
	restore()
}

func sparseDue(t *testing.T) (*fixture, time.Time) {
	t.Helper()
	f := setup(t)
	at := time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC)
	f.useClock(t, at.Add(time.Second))
	f.exec(t, `UPDATE scheduled_tasks SET cron_expression='0 0 * 2 TUE#5', timezone='UTC',
	    sync_status='SYNCED', next_run_at=$1`, at)
	return f, at
}

func TestSparseDueAndRecovery(t *testing.T) {
	f, at := sparseDue(t)
	ctx := t.Context()
	var calls atomic.Int32
	execute := func(context.Context, core.Claim) (json.RawMessage, error) {
		calls.Add(1)
		return nil, nil
	}
	w := f.worker(t, execute)
	check(t, w.schedule(ctx))
	f.assert(t, "count(*)=1 AND min(scheduled_at)=$1 AND min(status)='QUEUED' FROM scheduled_task_runs", at)
	f.assert(t, "count(*)=1 AND min(operation)='ENQUEUE' FROM scheduled_task_outbox")
	f.assert(t, "status=1 AND version=1 AND next_run_at IS NULL AND sync_status='FAILED' FROM scheduled_tasks")
	var revision string
	check(t, f.pool.QueryRow(ctx, "SELECT xmin::text FROM scheduled_tasks").Scan(&revision))
	check(t, w.schedule(ctx))
	check(t, w.store.WithTxScope(ctx, pgx.TxOptions{}, func(q *db.Queries, tx pgx.Tx) error {
		task, err := q.SchedulerDefinitionLock(ctx, f.task)
		if err != nil {
			return err
		}
		return w.writer.DefinitionChanged(ctx, tx, task, core.Upsert)
	}))
	f.exec(t, "UPDATE scheduled_task_outbox SET available_at=statement_timestamp()")
	check(t, w.dispatch(ctx))
	restarted := f.worker(t, execute)
	f.exec(t, "UPDATE scheduled_task_outbox SET status='PENDING' WHERE operation='UPSERT'")
	check(t, restarted.dispatch(ctx))
	check(t, restarted.reconcile(ctx))
	check(t, restarted.schedule(ctx))
	f.assert(t, "xmin::text=$1 AND sync_status='FAILED' AND next_run_at IS NULL FROM scheduled_tasks", revision)
	f.assert(t, "count(*)=2 AND min(status)='SYNCED' AND max(status)='SYNCED' FROM scheduled_task_outbox")
	key, err := core.ScheduledKey(f.task, 1, at)
	check(t, err)
	job := f.job(t, key)
	start(t, restarted)
	eventually(t, func() bool {
		record, err := restarted.store.Queries().SchedulerRunFind(ctx, job.RunID)
		return err == nil && record.Status == "SUCCESS"
	})
	f.assert(t, "last_run_status='SUCCESS' AND sync_status='FAILED' FROM scheduled_tasks")
	f.assert(t, "count(*)=1 AND min(attempt_count)=1 FROM scheduled_task_runs")

	// Restore the cursor after deleting details. The same failure should
	// only clear the cursor and must not recreate the retained occurrence.
	check(t, restarted.runs.Delete(ctx, job.RunID))
	f.exec(t, "UPDATE scheduled_tasks SET next_run_at=$1, sync_status='SYNCED'", at)
	check(t, restarted.schedule(ctx))
	f.assert(t, "sync_status='FAILED' AND next_run_at IS NULL FROM scheduled_tasks")
	f.assert(t, "count(*)=0 FROM scheduled_task_runs")
	f.assert(t, "count(*)=1 FROM scheduled_task_outbox WHERE operation='ENQUEUE'")

	f.exec(t, "UPDATE test_clock SET at='2029-01-01 00:00:00+00'")
	check(t, restarted.reconcile(ctx))
	f.assert(t, `next_run_at='2056-02-29 00:00:00+00' AND sync_status='SYNCED'
	    AND version=1 AND status=1 AND last_run_status='SUCCESS' FROM scheduled_tasks`)
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
}

type failEventID struct{ calls int }

func (ids *failEventID) NextID() (int64, error) {
	ids.calls++
	if ids.calls == 2 {
		return 0, errors.New("event ID unavailable")
	}
	return 1, nil
}

func TestSparseDueRollback(t *testing.T) {
	f, at := sparseDue(t)
	w := f.worker(t, nil)
	checkRollback := func() {
		t.Helper()
		if err := w.schedule(t.Context()); err == nil {
			t.Fatal("expected scheduling error")
		}
		f.assert(t, "count(*)=0 FROM scheduled_task_runs")
		f.assert(t, "count(*)=0 FROM scheduled_task_outbox")
		f.assert(t, "status=1 AND version=1 AND next_run_at=$1 AND sync_status='SYNCED' FROM scheduled_tasks", at)
	}
	ids := &failEventID{}
	w.writer.IDs = ids
	checkRollback()
	if ids.calls != 2 {
		t.Fatalf("expected failed event ID after writing the snapshot, calls=%d", ids.calls)
	}
	w.writer.IDs = &f.ids
	f.exec(t, "UPDATE scheduled_tasks SET handler_key='missing.handler'")
	checkRollback()
	f.exec(t, "UPDATE scheduled_tasks SET handler_key='system.health-check', cron_expression='0 0 31 2 *'")
	checkRollback()
	f.exec(t, "UPDATE scheduled_tasks SET cron_expression='invalid'")
	checkRollback()
	f.exec(t, `UPDATE scheduled_tasks SET cron_expression='0 0 * 2 TUE#5';
	    ALTER TABLE scheduled_task_outbox ADD CONSTRAINT reject_enqueue CHECK (operation <> 'ENQUEUE')`)
	checkRollback()
	f.exec(t, `ALTER TABLE scheduled_task_outbox DROP CONSTRAINT reject_enqueue;
	    ALTER TABLE scheduled_tasks ADD CONSTRAINT reject_failed CHECK (sync_status <> 'FAILED')`)
	checkRollback()
}
