package run

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"go-web/server/internal/modules/scheduler/core"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/testutil"
)

func fixture(t *testing.T) (*Service, *pgxpool.Pool) {
	t.Helper()
	pool := testutil.NewPostgres(t)
	execSQL(t, pool, `INSERT INTO scheduled_tasks (id, name, handler_key, cron_expression, timezone, status, timeout_ms)
	    VALUES (1, 'health', 'system.health-check', '* * * * *', 'UTC', 1, 1000)`)
	return New(store.New(pool)), pool
}

func execSQL(t *testing.T, pool *pgxpool.Pool, query string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func TestLeaseFencesOldOwnerAndTaskOverlap(t *testing.T) {
	svc, pool := fixture(t)
	ctx := t.Context()
	first := core.Job{RunID: 10, TaskID: 1, DefinitionVersion: 1, TriggerType: core.Scheduled, ExecutionKey: "scheduled:1:v1:10"}
	other := core.Job{RunID: 11, TaskID: 1, DefinitionVersion: 1, TriggerType: core.Scheduled, ExecutionKey: "scheduled:1:v1:11"}
	for _, job := range []core.Job{first, other} {
		execSQL(t, pool, `INSERT INTO scheduled_task_runs
		    (id, task_id, task_name, handler_key, trigger_type, status, execution_key, definition_version)
		    VALUES ($1, 1, 'snapshot', 'system.health-check', 'SCHEDULED', 'QUEUED', $2, 1)`, job.RunID, job.ExecutionKey)
	}
	var wg sync.WaitGroup
	claimed := make(chan core.Claim, 6)
	for range 6 {
		wg.Go(func() {
			claim, err := svc.Claim(ctx, first)
			if err == nil {
				claimed <- claim
			} else if !errors.Is(err, ErrBusy) {
				t.Errorf("unexpected claim: %v", err)
			}
		})
	}
	wg.Wait()
	close(claimed)
	if len(claimed) != 1 {
		t.Fatalf("claims=%d", len(claimed))
	}
	claim := <-claimed
	if claim.Run.AttemptCount != 1 || claim.TimeoutMs != 1000 || claim.Run.TaskName != "snapshot" {
		t.Fatalf("claim lost execution snapshot: %+v", claim)
	}
	if err := svc.Heartbeat(ctx, claim); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Claim(ctx, other); !errors.Is(err, ErrOverlap) {
		t.Fatalf("second run overlapped: %v", err)
	}
	if err := svc.Skip(ctx, other, "OVERLAP"); err != nil {
		t.Fatal(err)
	}
	if err := svc.Skip(ctx, first, "duplicate"); !errors.Is(err, ErrBusy) {
		t.Fatalf("skip replaced active lease: %v", err)
	}

	execSQL(t, pool, `UPDATE scheduled_task_runs SET lease_expires_at=now()-interval '1 second' WHERE id=10`)
	if err := svc.Heartbeat(ctx, claim); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("expired token was extended: %v", err)
	}
	if err := svc.Finish(ctx, claim, core.Outcome{Status: "FAILED"}); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("expired token could finish: %v", err)
	}
	first.TriggerType = core.Recovery
	newClaim, err := svc.Claim(ctx, first)
	if err != nil || newClaim.Run.AttemptCount != 2 || newClaim.Token == claim.Token {
		t.Fatalf("takeover: %+v %v", newClaim, err)
	}
	if err = svc.Finish(ctx, claim, core.Outcome{Status: "FAILED"}); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("stale owner could finish: %v", err)
	}

	output := []byte(`{"example":"` + strings.Repeat("測", 25_000) + `"}`)
	if err = svc.Finish(ctx, newClaim, core.Outcome{Status: "SUCCESS", Output: output}); err != nil {
		t.Fatal(err)
	}
	record, err := svc.Find(ctx, first.RunID)
	if err != nil || record.Status != "SUCCESS" || record.AttemptCount != 2 || !record.DurationMs.Valid ||
		len(record.Output) > core.MaxOutputBytes || !strings.Contains(string(record.Output), `"truncated": true`) {
		t.Fatalf("terminal result failed validation: %v", err)
	}
	if _, err = svc.Claim(ctx, first); !errors.Is(err, ErrTerminal) {
		t.Fatalf("terminal run reclaim: %v", err)
	}
	var status string
	if err := pool.QueryRow(ctx, "SELECT last_run_status FROM scheduled_tasks WHERE id=1").Scan(&status); err != nil || status != "SUCCESS" {
		t.Fatalf("task result: %s %v", status, err)
	}
	if err := svc.Delete(ctx, first.RunID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Claim(ctx, first); !errors.Is(err, core.ErrRetained) {
		t.Fatalf("archived execution was not retained: %v", err)
	}
	if err := svc.Skip(ctx, first, "delayed"); err != nil {
		t.Fatal(err)
	}
}

func TestRecoveryRotatesAndConcurrentCleanupRetainsManual(t *testing.T) {
	svc, pool := fixture(t)
	ctx := t.Context()
	execSQL(t, pool, `INSERT INTO scheduled_task_runs
	    (id, task_id, task_name, handler_key, trigger_type, status, execution_key, definition_version, lease_expires_at)
	    SELECT n, 1, 'health', 'system.health-check', 'SCHEDULED', 'QUEUED', 'queued:' || n, 1, NULL
	    FROM generate_series(1, 125) n`)
	execSQL(t, pool, `INSERT INTO scheduled_task_runs
	    (id, task_id, task_name, handler_key, trigger_type, status, execution_key, definition_version, lease_expires_at, finished_at)
	    VALUES (126, 1, 'health', 'system.health-check', 'MANUAL', 'RUNNING', 'expired', 1, now()-interval '1 second', NULL),
	           (127, 1, 'health', 'system.health-check', 'SCHEDULED', 'RUNNING', 'active', 1, now()+interval '5 minutes', NULL),
	           (128, 1, 'health', 'system.health-check', 'SCHEDULED', 'QUEUED', 'stale', 0, NULL, NULL),
	           (129, 1, 'health', 'system.health-check', 'MANUAL', 'FAILED', 'manual', 1, NULL, now())`)
	first, err := svc.Recoverable(ctx, 100)
	if err != nil || len(first) != 100 {
		t.Fatalf("first recovery page: %d %v", len(first), err)
	}
	for _, job := range first {
		if err := svc.TouchRecoveryAttempt(ctx, job.RunID); err != nil {
			t.Fatal(err)
		}
	}
	second, err := svc.Recoverable(ctx, 26)
	if err != nil || len(second) != 26 || second[0].RunID != 101 || second[25].RunID != 126 || second[25].TriggerType != core.Manual {
		t.Fatalf("recovery did not rotate to older candidates: %v %v", second, err)
	}

	if err := httpx.FromError(svc.Delete(ctx, 129), false); err == nil || err.Code != 409 {
		t.Fatalf("manual terminal run deletion: %v", err)
	}
	seedTerminal(t, pool, 1000, 2100)
	var wg sync.WaitGroup
	deleted := make(chan int64, 2)
	for range 2 {
		wg.Go(func() {
			n, err := svc.Clean(ctx)
			if err != nil {
				t.Error(err)
			}
			deleted <- n
		})
	}
	wg.Wait()
	if n := <-deleted + <-deleted; n != 1101 {
		t.Fatalf("cleanup count=%d", n)
	}
	var retained, manual int
	err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM scheduled_task_execution_tombstones),
	    (SELECT count(*) FROM scheduled_task_runs WHERE id=129 OR id=127)`).Scan(&retained, &manual)
	if err != nil || retained != 1101 || manual != 2 {
		t.Fatalf("cleanup retention: tombstones=%d active or manual=%d %v", retained, manual, err)
	}
}

func TestCleanReturnsCommittedBatchesWhenLaterBatchTimesOut(t *testing.T) {
	svc, pool := fixture(t)
	seedTerminal(t, pool, 1000, 1600)
	execSQL(t, pool, `CREATE FUNCTION wait_on_batch() RETURNS trigger LANGUAGE plpgsql AS $$
	    BEGIN
	        IF OLD.id >= 1500 THEN PERFORM pg_sleep(10); END IF;
	        RETURN OLD;
	    END $$;
	    CREATE TRIGGER wait_on_batch BEFORE DELETE ON scheduled_task_runs FOR EACH ROW EXECUTE FUNCTION wait_on_batch()`)
	count, err := svc.DeleteOlderThan(t.Context(), 30, time.Second)
	if err != nil || count != 500 {
		t.Fatalf("partial cleanup: count=%d err=%v", count, err)
	}
	var remaining, retained int
	err = pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM scheduled_task_runs), (SELECT count(*) FROM scheduled_task_execution_tombstones)`).Scan(&remaining, &retained)
	if err != nil || remaining != 101 || retained != 500 {
		t.Fatalf("partial batch leaked: remaining=%d retained=%d %v", remaining, retained, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if n, err := svc.Clean(ctx); !errors.Is(err, context.Canceled) || n != 0 {
		t.Fatalf("cancellation: %d %v", n, err)
	}
}

func seedTerminal(t *testing.T, pool *pgxpool.Pool, first, last int64) {
	t.Helper()
	execSQL(t, pool, `INSERT INTO scheduled_task_runs
	    (id, task_id, task_name, handler_key, trigger_type, status, execution_key, definition_version, finished_at)
	    SELECT n, 1, 'health', 'system.health-check', 'SCHEDULED', 'SUCCESS', 'completed:' || n, 1, now()-interval '31 days'
	    FROM generate_series($1::bigint, $2::bigint) n`, first, last)
}
