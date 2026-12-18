package core

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"go-web/server/internal/db"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/testutil"
)

type testIDs struct {
	next atomic.Int64
	fail int64
}

func (s *testIDs) NextID() (int64, error) {
	i := s.next.Add(1)
	if i == s.fail {
		return 0, errors.New("ID unavailable")
	}
	return i, nil
}

func TestOutboxTransaction(t *testing.T) {
	pool := testutil.NewPostgres(t)
	ctx := t.Context()
	s := store.New(pool)
	w := Writer{IDs: &testIDs{}}
	task := db.ScheduledTask{ID: 19, Name: "旧名称", Version: 1, CronExpression: "30 3 * * *", Timezone: "Asia/Shanghai", HandlerKey: CleanupLogs, Parameters: []byte("{}"), TimeoutMs: 30000}
	_, err := pool.Exec(ctx, `INSERT INTO scheduled_tasks(id,name,handler_key,cron_expression,timezone) VALUES ($1,$2,$3,$4,$5)`, task.ID, task.Name, task.HandlerKey, task.CronExpression, task.Timezone)
	if err != nil {
		t.Fatal(err)
	}
	tx := func(fn func(pgx.Tx) error) error {
		return s.WithTxScope(ctx, pgx.TxOptions{}, func(_ *db.Queries, tx pgx.Tx) error { return fn(tx) })
	}
	counts := func(runs, events int) {
		t.Helper()
		var n, m int
		if err := pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM scheduled_task_runs), (SELECT count(*) FROM scheduled_task_outbox)").Scan(&n, &m); err != nil || n != runs || m != events {
			t.Fatalf("runs=%d events=%d err=%v", n, m, err)
		}
	}
	now := time.UnixMilli(1704067200123)
	err = tx(func(tx pgx.Tx) error {
		if err := w.DefinitionChanged(ctx, tx, task, Upsert); err != nil {
			return err
		}
		broken := Writer{IDs: &testIDs{fail: 2}}
		_, err := broken.QueueManual(ctx, tx, task, 33, testUUID, now)
		return err
	})
	if err == nil || err.Error() != "ID unavailable" {
		t.Fatal(err)
	}
	counts(0, 0)
	var wg sync.WaitGroup
	ids := make(chan int64, 8)
	for range 8 {
		wg.Go(func() {
			var run db.ScheduledTaskRun
			err := tx(func(tx pgx.Tx) error {
				var err error
				run, err = w.QueueManual(ctx, tx, task, 33, testUUID, now)
				return err
			})
			if err != nil {
				t.Error(err)
				return
			}
			ids <- run.ID
		})
	}
	wg.Wait()
	close(ids)
	var first int64
	for id := range ids {
		if id <= 0 || first != 0 && first != id {
			t.Fatal("duplicate execution")
		}
		first = id
	}
	counts(1, 1)
	var payload []byte
	var job Job
	if err = pool.QueryRow(ctx, "SELECT payload FROM scheduled_task_outbox WHERE operation='ENQUEUE'").Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(payload, &job); err != nil || job.RunID != first || job.TaskID != 19 || job.TriggeredBy != 33 || job.TriggerType != Manual || job.ScheduledAt != "2024-01-01T00:00:00.123Z" || job.JobID != JobID(job.ExecutionKey) {
		t.Fatal(job, err)
	}
	task.Status = 1
	task.Version = 2
	task.Name = "新名称"
	if err = tx(func(tx pgx.Tx) error {
		for range 2 {
			if err := w.DefinitionChanged(ctx, tx, task, Upsert); err != nil {
				return err
			}
			if _, err := w.QueueScheduled(ctx, tx, task, now); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	counts(2, 3)
	var name string
	if err = pool.QueryRow(ctx, "SELECT task_name FROM scheduled_task_runs WHERE id=$1", first).Scan(&name); err != nil || name != "旧名称" {
		t.Fatal(name, err)
	}
	later := now.Add(time.Hour)
	key, _ := ScheduledKey(19, 2, later)
	if _, err = pool.Exec(ctx, `INSERT INTO scheduled_task_execution_tombstones(execution_key,run_id,terminal_status) VALUES ($1,99,'SUCCESS')`, key); err != nil {
		t.Fatal(err)
	}
	err = tx(func(tx pgx.Tx) error { _, err := w.QueueScheduled(ctx, tx, task, later); return err })
	if !errors.Is(err, ErrRetained) {
		t.Fatal(err)
	}
	counts(2, 3)
	if err = tx(func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "DELETE FROM scheduled_tasks WHERE id=19"); err != nil {
			return err
		}
		return w.DefinitionChanged(ctx, tx, task, Remove)
	}); err != nil {
		t.Fatal(err)
	}
	counts(2, 4)
	previous, err := s.Queries().SchedulerCoreFindRun(ctx, job.ExecutionKey)
	if err != nil || previous.TaskID.Valid || previous.ID != first {
		t.Fatal(previous, err)
	}
}

func TestDispatchLock(t *testing.T) {
	pool := testutil.NewPostgres(t)
	var locks SessionLocks = store.New(pool)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	entered := false
	try := func(ctx context.Context) (bool, error) {
		return locks.TryWithSessionLock(ctx, DispatchLock, func(context.Context) error { entered = true; return nil })
	}
	if err := locks.WithSessionLock(ctx, DispatchLock, func(ctx context.Context) error {
		ok, err := try(ctx)
		if err != nil || ok || entered {
			t.Errorf("busy lock: acquired=%t entered=%t err=%v", ok, entered, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if ok, err := try(ctx); err != nil || !ok || !entered {
		t.Fatal(ok, entered, err)
	}
}
