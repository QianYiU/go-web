package worker

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"go-web/server/internal/db"
	"go-web/server/internal/modules/scheduler/core"
	"go-web/server/internal/modules/scheduler/definition"
	"go-web/server/internal/modules/scheduler/run"
	"go-web/server/internal/platform/jobqueue"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/shared/security"
	"go-web/server/internal/testutil"
)

type testIDs struct{ next atomic.Int64 }

func (ids *testIDs) NextID() (int64, error) { return ids.next.Add(1), nil }

type executeFunc func(context.Context, core.Claim) (json.RawMessage, error)

func (f executeFunc) Execute(ctx context.Context, c core.Claim) (json.RawMessage, error) {
	return f(ctx, c)
}

type fixture struct {
	pool   *pgxpool.Pool
	ids    testIDs
	conn   asynq.RedisClientOpt
	prefix string
	task   int64
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func setup(t *testing.T) *fixture {
	t.Helper()
	pool := testutil.NewPostgres(t)
	addr := os.Getenv("GO_WEB_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("GO_WEB_TEST_REDIS_ADDR is unset")
	}
	queueDB, err := strconv.Atoi(os.Getenv("GO_WEB_TEST_ASYNQ_REDIS_DB"))
	check(t, err)
	businessDB, err := strconv.Atoi(os.Getenv("GO_WEB_TEST_REDIS_DB"))
	check(t, err)
	if queueDB < 0 || businessDB < 0 || queueDB == businessDB {
		t.Fatal("distinct Redis test databases required")
	}
	conn := asynq.RedisClientOpt{Addr: addr, Password: os.Getenv("GO_WEB_TEST_REDIS_PASSWORD"), DB: queueDB}
	f := &fixture{pool: pool, conn: conn, prefix: "go-web:t3:" + uuid.NewString(), task: rand.Int64N(1<<60) + 1}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		queue := f.prefix + ":" + core.QueueName
		inspector := asynq.NewInspector(conn)
		defer inspector.Close()
		err := inspector.DeleteQueue(queue, true)
		if err != nil && !errors.Is(err, asynq.ErrQueueNotFound) {
			t.Error(err)
		}
		// DeleteQueue leaves per-queue statistics and completed task keys.
		r := redis.NewClient(&redis.Options{Addr: addr, Password: conn.Password, DB: queueDB})
		defer r.Close()
		iter := r.Scan(ctx, 0, "asynq:{"+queue+"}:*", 256).Iterator()
		for iter.Next(ctx) {
			if err := r.Del(ctx, iter.Val()).Err(); err != nil {
				t.Error(err)
			}
		}
		if err := iter.Err(); err != nil {
			t.Error(err)
		}
	})
	f.exec(t, `INSERT INTO scheduled_tasks(id,name,handler_key,cron_expression,timezone,status,timeout_ms,sync_status)
        VALUES ($1,'health','system.health-check','0 0 1 * *','Asia/Shanghai',1,30000,'PENDING')`, f.task)
	return f
}

func (f *fixture) worker(t *testing.T, execute executeFunc) *Worker {
	t.Helper()
	jobs, err := jobqueue.New(jobqueue.Options{Addr: f.conn.Addr, DB: f.conn.DB, Password: f.conn.Password, Prefix: f.prefix,
		Queues: map[string]int{core.QueueName: 1}, Concurrency: 2, ShutdownTimeout: 2 * time.Second})
	check(t, err)
	w, err := New(store.New(f.pool), &f.ids, jobs, execute, f.conn, f.prefix, 30)
	check(t, err)
	t.Cleanup(func() {
		if err := errors.Join(jobs.Shutdown(), w.Close()); err != nil {
			t.Error(err)
		}
	})
	check(t, w.Register())
	return w
}

func start(t *testing.T, w *Worker) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- w.jobs.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	eventually(t, w.jobs.Running)
}

func eventually(t *testing.T, ok func() bool) {
	t.Helper()
	until := time.Now().Add(8 * time.Second)
	for !ok() {
		if time.Now().After(until) {
			t.Fatal("condition not reached")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (f *fixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	_, err := f.pool.Exec(t.Context(), sql, args...)
	check(t, err)
}

func (f *fixture) assert(t *testing.T, condition string, args ...any) {
	t.Helper()
	var ok bool
	check(t, f.pool.QueryRow(t.Context(), "SELECT "+condition, args...).Scan(&ok))
	if !ok {
		t.Fatalf("expected %s", condition)
	}
}

func (f *fixture) manual(t *testing.T, w *Worker) core.Job {
	t.Helper()
	ctx := t.Context()
	var record db.ScheduledTaskRun
	check(t, w.store.WithTxScope(ctx, pgx.TxOptions{}, func(q *db.Queries, tx pgx.Tx) error {
		task, err := q.SchedulerDefinitionLock(ctx, f.task)
		if err != nil {
			return err
		}
		record, err = w.writer.QueueManual(ctx, tx, task, 42, uuid.NewString(), time.Now())
		return err
	}))
	return f.job(t, record.ExecutionKey)
}

func (f *fixture) job(t *testing.T, key string) core.Job {
	t.Helper()
	var job core.Job
	check(t, f.pool.QueryRow(t.Context(), "SELECT payload FROM scheduled_task_outbox WHERE event_key=$1", "enqueue:"+key).Scan(&job))
	return job
}

func TestWorkersRedisRecovery(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	var calls atomic.Int32
	release := make(chan struct{})
	execute := func(ctx context.Context, c core.Claim) (json.RawMessage, error) {
		calls.Add(1)
		select {
		case <-release:
			return json.RawMessage(`{"ok":true}`), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	a, b := f.worker(t, execute), f.worker(t, execute)
	check(t, a.reconcile(ctx))
	f.assert(t, "sync_status='SYNCED' AND next_run_at>now() FROM scheduled_tasks")
	at := time.Date(2025, 12, 1, 16, 0, 0, 0, time.UTC)
	f.exec(t, "UPDATE scheduled_tasks SET next_run_at=$1", at)
	var group sync.WaitGroup
	for _, w := range []*Worker{a, b} {
		group.Go(func() {
			if err := w.schedule(ctx); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	key, _ := core.ScheduledKey(f.task, 1, at)
	job := f.job(t, key)
	f.assert(t, "count(*)=1 AND min(scheduled_at)=$1 FROM scheduled_task_runs", at)
	f.assert(t, "next_run_at>now() FROM scheduled_tasks")
	check(t, a.dispatch(ctx))
	// Redis received the task but the dispatcher crashed before acknowledging.
	f.exec(t, "UPDATE scheduled_task_outbox SET status='PROCESSING', claimed_at=now()-interval '6 minutes',synced_at=NULL")
	check(t, b.dispatch(ctx))
	f.assert(t, "status='SYNCED' AND attempt_count=2 FROM scheduled_task_outbox")
	info, err := a.inspector.GetQueueInfo(a.queue)
	check(t, err)
	if info.Pending != 1 {
		t.Fatalf("deliveries=%d", info.Pending)
	}
	check(t, a.inspector.DeleteTask(a.queue, job.JobID))
	check(t, b.reconcile(ctx))
	infoJob, err := a.inspector.GetTaskInfo(a.queue, job.JobID)
	check(t, err)
	var restored core.Job
	check(t, json.Unmarshal(infoJob.Payload, &restored))
	if restored.TriggerType != core.Recovery || restored.RunID != job.RunID {
		t.Fatal(restored)
	}
	check(t, b.inspector.ArchiveTask(b.queue, job.JobID))
	check(t, a.reconcile(ctx))
	start(t, a)
	start(t, b)
	eventually(t, func() bool { return calls.Load() == 1 })
	check(t, b.consume(ctx, job))
	second := f.manual(t, b)
	check(t, b.dispatch(ctx))
	eventually(t, func() bool {
		record, err := b.store.Queries().SchedulerRunFind(ctx, second.RunID)
		return err == nil && record.SkipReason.String == "OVERLAP"
	})
	close(release)
	eventually(t, func() bool {
		record, err := b.store.Queries().SchedulerRunFind(ctx, job.RunID)
		return err == nil && record.Status == "SUCCESS" && record.AttemptCount == 1
	})
	check(t, a.runs.Delete(ctx, job.RunID))
	check(t, b.consume(ctx, job))
	if calls.Load() != 1 {
		t.Fatal("delayed delivery executed twice")
	}
}

func TestLockLossAndRestart(t *testing.T) {
	f := setup(t)
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	releaseHandler := sync.OnceFunc(func() { close(release) })
	defer releaseHandler()
	execute := func(ctx context.Context, c core.Claim) (json.RawMessage, error) {
		if calls.Add(1) == 1 {
			close(started)
			<-ctx.Done()
			<-release
		}
		return json.RawMessage(`{}`), nil
	}
	a, b := f.worker(t, execute), f.worker(t, execute)
	job := f.manual(t, a)
	check(t, a.dispatch(ctx))
	// Pin the lock to a test-only pool and close only its client socket.
	cfg := f.pool.Config()
	socket := make(chan net.Conn, 1)
	cfg.PrepareConn = func(_ context.Context, c *pgx.Conn) (bool, error) { socket <- c.PgConn().Conn(); return true, nil }
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	check(t, err)
	t.Cleanup(pool.Close)
	a.store = store.New(pool)
	done := make(chan error, 1)
	go func() { done <- a.consume(ctx, job) }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	check(t, (<-socket).Close())
	// Wait for PostgreSQL to release the lock while the old handler is still
	// unwinding. The live lease must survive every definition mutation.
	lockAvailable := func() bool {
		var acquired bool
		check(t, f.pool.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock($1)", f.task).Scan(&acquired))
		return acquired
	}
	eventually(t, lockAvailable)
	svc := definition.New(b.store, &f.ids)
	assertConflict := func(err error) {
		t.Helper()
		var conflict *httpx.APIError
		if !errors.As(err, &conflict) || conflict.Code != 409 {
			t.Fatalf("expected a conflict during a live lease, got %v", err)
		}
	}
	_, err = svc.Update(ctx, security.Actor{}, f.task, definition.Patch{ExpectedVersion: 1})
	assertConflict(err)
	_, err = svc.SetStatus(ctx, security.Actor{}, f.task, 0, 1)
	assertConflict(err)
	assertConflict(svc.Delete(ctx, security.Actor{}, f.task, 1))
	f.assert(t, "status=1 AND version=1 FROM scheduled_tasks")
	f.assert(t, "count(*)=0 FROM scheduled_task_execution_tombstones")
	f.assert(t, "count(*)=1 FROM scheduled_task_outbox")
	releaseHandler()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	f.assert(t, "status='RUNNING' AND lease_expires_at>now() AND output IS NULL FROM scheduled_task_runs")
	check(t, b.inspector.DeleteTask(b.queue, job.JobID))
	check(t, b.reconcile(ctx))
	if _, err := b.inspector.GetTaskInfo(b.queue, job.JobID); !errors.Is(err, asynq.ErrTaskNotFound) && !errors.Is(err, asynq.ErrQueueNotFound) {
		t.Fatal(err)
	}
	f.exec(t, "UPDATE scheduled_task_runs SET lease_expires_at=now()-interval '1 second'")
	check(t, b.reconcile(ctx))
	start(t, b)
	eventually(t, func() bool {
		record, err := b.store.Queries().SchedulerRunFind(ctx, job.RunID)
		return err == nil && record.Status == "SUCCESS" && record.TriggerType == "MANUAL" && record.AttemptCount == 2
	})
	if calls.Load() != 2 {
		t.Fatal(calls.Load())
	}
	eventually(t, lockAvailable)
	_, err = svc.Update(ctx, security.Actor{}, f.task, definition.Patch{ExpectedVersion: 1})
	check(t, err)
}

func TestTimeoutWaitsForHandler(t *testing.T) {
	f := setup(t)
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	f.exec(t, "UPDATE scheduled_tasks SET status=0,timeout_ms=1000")
	timedOut, release := make(chan struct{}), make(chan struct{})
	w := f.worker(t, func(task context.Context, _ core.Claim) (json.RawMessage, error) {
		<-task.Done()
		close(timedOut)
		select {
		case <-release:
		case <-ctx.Done():
		}
		return json.RawMessage(`{}`), nil
	})
	job := f.manual(t, w)
	done := make(chan error, 1)
	go func() { done <- w.consume(ctx, job) }()
	select {
	case <-timedOut:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	ok, err := w.store.TryWithSessionLock(ctx, f.task, func(context.Context) error { return nil })
	check(t, err)
	if ok {
		t.Error("lock released while handler was still running")
	}
	close(release)
	check(t, <-done)
	record, err := w.store.Queries().SchedulerRunFind(ctx, job.RunID)
	check(t, err)
	if record.Status != "FAILED" || !strings.Contains(record.ErrorMessage.String, "timed out") || record.Output != nil {
		t.Fatal(record)
	}
}

func TestOutboxBackoffAndRetention(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	w := f.worker(t, nil)
	job := f.manual(t, w)
	// A test-local TCP endpoint drops the Asynq connection. The real Redis
	// is untouched and the retry below uses the original producer.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	check(t, err)
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	failed := *w
	broken, err := jobqueue.New(jobqueue.Options{Addr: listener.Addr().String(), Prefix: f.prefix, Queues: map[string]int{core.QueueName: 1}})
	check(t, err)
	defer broken.Shutdown()
	failed.jobs = broken
	if err = failed.dispatch(ctx); err == nil {
		t.Fatal("expected interrupted delivery")
	}
	f.assert(t, `status='FAILED' AND last_error IS NOT NULL AND claimed_at IS NULL AND attempt_count=1
        AND available_at=updated_at+interval '5 seconds' FROM scheduled_task_outbox`)
	f.exec(t, "UPDATE scheduled_task_outbox SET available_at=now()+interval '1 day'")
	check(t, w.dispatch(ctx))
	check(t, w.reconcile(ctx))
	f.assert(t, "attempt_count=1 FROM scheduled_task_outbox")
	if _, err := w.inspector.GetTaskInfo(w.queue, job.JobID); !errors.Is(err, asynq.ErrTaskNotFound) && !errors.Is(err, asynq.ErrQueueNotFound) {
		t.Fatal(err)
	}
	f.exec(t, "UPDATE scheduled_task_outbox SET available_at=now()-interval '1 second',attempt_count=10")
	if err = failed.dispatch(ctx); err == nil {
		t.Fatal("expected second interrupted delivery")
	}
	f.assert(t, "available_at=updated_at+interval '5 minutes' FROM scheduled_task_outbox")
	f.exec(t, "UPDATE scheduled_task_outbox SET available_at=now()-interval '1 second'")
	check(t, w.dispatch(ctx))
	f.assert(t, "status='SYNCED' AND attempt_count=12 AND last_error IS NULL FROM scheduled_task_outbox")
	_, err = w.inspector.GetTaskInfo(w.queue, job.JobID)
	check(t, err)
	f.exec(t, `INSERT INTO scheduled_task_outbox(id,task_id,task_version,event_key,operation,payload,status,synced_at)
        SELECT -i,$1,1,'event'||i,'UPSERT','{}',CASE WHEN i=1 THEN 'PENDING' WHEN i=2 THEN 'PROCESSING'
        WHEN i=3 THEN 'FAILED' ELSE 'SYNCED' END, now()-interval '31 days' FROM generate_series(1,1005) AS i`, f.task)
	f.exec(t, `INSERT INTO scheduled_task_execution_tombstones(execution_key,run_id,task_id,terminal_status,completed_at,created_at)
        SELECT 'tombstone-'||i, 100000+i, $1, 'SUCCESS', now()-interval '31 days',
        CASE WHEN i <= 1003 THEN now()-interval '31 days' ELSE now()-interval '1 day' END
        FROM generate_series(1,1005) AS i`, f.task)
	check(t, w.clean(ctx))
	f.assert(t, "count(*)=4 AND count(DISTINCT status)=4 FROM scheduled_task_outbox")
	f.assert(t, "count(*)=2 AND min(created_at)>now()-interval '2 days' FROM scheduled_task_execution_tombstones WHERE task_id=$1", f.task)
}

func TestDefinitionDelivery(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	w := f.worker(t, func(context.Context, core.Claim) (json.RawMessage, error) {
		t.Error("invalid definition executed")
		return nil, nil
	})
	emit := func(op core.Operation) {
		t.Helper()
		check(t, w.store.WithTxScope(ctx, pgx.TxOptions{}, func(q *db.Queries, tx pgx.Tx) error {
			task, err := q.SchedulerDefinitionLock(ctx, f.task)
			if err != nil {
				return err
			}
			return w.writer.DefinitionChanged(ctx, tx, task, op)
		}))
	}
	emit(core.Upsert)
	check(t, w.dispatch(ctx))
	f.assert(t, "sync_status='SYNCED' AND next_run_at>now() FROM scheduled_tasks")
	f.exec(t, "UPDATE scheduled_tasks SET next_run_at='2025-01-01 00:00:00+00'")
	f.exec(t, "UPDATE scheduled_task_outbox SET status='PROCESSING',claimed_at=NULL")
	check(t, w.dispatch(ctx))
	f.assert(t, "next_run_at='2025-01-01 00:00:00+00' FROM scheduled_tasks")
	check(t, w.schedule(ctx))
	key, _ := core.ScheduledKey(f.task, 1, time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC))
	job := f.job(t, key)
	f.exec(t, "UPDATE scheduled_tasks SET status=0")
	check(t, w.consume(ctx, job))
	f.assert(t, "status='SKIPPED' AND skip_reason='TASK_DISABLED' FROM scheduled_task_runs")
	f.exec(t, "UPDATE scheduled_tasks SET version=2,sync_status='PENDING'")
	emit(core.Remove)
	check(t, w.dispatch(ctx))
	f.assert(t, "sync_status='SYNCED' AND next_run_at IS NULL FROM scheduled_tasks")
	stale := f.manual(t, w)
	f.exec(t, "UPDATE scheduled_tasks SET version=3,status=1,sync_status='PENDING'")
	f.exec(t, "UPDATE scheduled_task_outbox SET status='PENDING' WHERE operation='REMOVE'")
	check(t, w.dispatch(ctx))
	f.assert(t, "sync_status='PENDING' AND next_run_at IS NULL FROM scheduled_tasks")
	check(t, w.consume(ctx, stale))
	f.assert(t, "skip_reason='STALE_DEFINITION' FROM scheduled_task_runs WHERE id=$1", stale.RunID)
	deleted := f.manual(t, w)
	f.exec(t, "DELETE FROM scheduled_tasks")
	check(t, w.consume(ctx, deleted))
	f.assert(t, "skip_reason='TASK_NOT_FOUND' FROM scheduled_task_runs WHERE id=$1", deleted.RunID)
}

func TestHeartbeatRejectsLostLease(t *testing.T) {
	f := setup(t)
	ctx, cancel := context.WithTimeout(t.Context(), 18*time.Second)
	defer cancel()
	started := make(chan struct{})
	w := f.worker(t, func(ctx context.Context, c core.Claim) (json.RawMessage, error) {
		close(started)
		<-ctx.Done()
		return json.RawMessage(`{}`), nil
	})
	job := f.manual(t, w)
	done := make(chan error, 1)
	go func() { done <- w.consume(ctx, job) }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	f.exec(t, "UPDATE scheduled_task_runs SET lease_token=$1", uuid.NewString())
	if err := <-done; !errors.Is(err, run.ErrLeaseLost) {
		t.Fatalf("lost lease returned %v", err)
	}
	f.assert(t, "status='RUNNING' AND output IS NULL AND finished_at IS NULL FROM scheduled_task_runs")
}
