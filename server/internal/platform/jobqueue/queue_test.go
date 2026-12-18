package jobqueue

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hibiken/asynq"
)

func TestValidationAndLazyConnection(t *testing.T) {
	if _, err := New(Options{Addr: "localhost:6379", Prefix: "bad*prefix"}); err == nil {
		t.Fatal("expected invalid prefix")
	}
	q, err := New(Options{Addr: "127.0.0.1:1", Prefix: "go-web:test", DB: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer q.Shutdown()
	if _, err := q.Enqueue(context.Background(), "unconfigured", "task", nil); err == nil {
		t.Fatal("expected unknown queue")
	}
	if err := q.Run(context.Background()); err == nil {
		t.Fatal("empty worker must not start")
	}
}

func TestHandlerRequiresExactTaskType(t *testing.T) {
	q, err := New(Options{Addr: "127.0.0.1:1", Prefix: "go-web:test", DB: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer q.Shutdown()
	var called atomic.Bool
	if err := q.Handle("mail", asynq.HandlerFunc(func(context.Context, *asynq.Task) error {
		called.Store(true)
		return nil
	})); err != nil {
		t.Fatal(err)
	}
	// ServeMux does prefix matching, so verify the wrapper rejects a suffix.
	err = q.mux.ProcessTask(context.Background(), asynq.NewTask("go-web:test:mailer", nil))
	if err == nil || called.Load() {
		t.Fatalf("prefix-matched another task type: err=%v called=%v", err, called.Load())
	}
}

func TestRedisIntegration(t *testing.T) {
	addr := os.Getenv("GO_WEB_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("GO_WEB_TEST_REDIS_ADDR is unset")
	}
	db, err := strconv.Atoi(os.Getenv("GO_WEB_TEST_ASYNQ_REDIS_DB"))
	if err != nil {
		t.Fatal(err)
	}
	cacheDB, err := strconv.Atoi(os.Getenv("GO_WEB_TEST_REDIS_DB"))
	if err != nil {
		t.Fatal(err)
	}
	if db == cacheDB {
		t.Fatal("Asynq test DB must differ from cache test DB")
	}
	var random [12]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	prefix := "go-web:b3:" + hex.EncodeToString(random[:])
	queueName := prefix + ":integration"
	conn := asynq.RedisClientOpt{Addr: addr, Password: os.Getenv("GO_WEB_TEST_REDIS_PASSWORD"), DB: db}
	inspector := asynq.NewInspector(conn)
	defer inspector.Close()
	defer func() {
		// This queue has a cryptographically unique name; no other queue is touched.
		if err := inspector.DeleteQueue(queueName, true); err != nil {
			t.Error(err)
		}
	}()
	q, err := New(Options{Addr: addr, Password: os.Getenv("GO_WEB_TEST_REDIS_PASSWORD"), DB: db, Prefix: prefix, Queues: map[string]int{"integration": 1}, Concurrency: 1, ShutdownTimeout: 3 * time.Second, RetryDelay: func(int, error, *asynq.Task) time.Duration { return 100 * time.Millisecond }})
	if err != nil {
		t.Fatal(err)
	}
	defer q.Shutdown()
	if err := q.Ping(); err != nil {
		t.Fatal(err)
	}
	var attempts atomic.Int32
	completed := make(chan struct{}, 1)
	if err := q.Handle("retry", asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) error {
		if attempts.Add(1) == 1 {
			return errors.New("retry once")
		}
		completed <- struct{}{}
		return nil
	})); err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	if err := q.Handle("drain", asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) error {
		entered <- struct{}{}
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})); err != nil {
		t.Fatal(err)
	}
	workerCtx, cancel := context.WithCancel(context.Background())
	workerDone := make(chan error, 1)
	go func() { workerDone <- q.Run(workerCtx) }()
	defer cancel()
	enqueueCtx, stop := context.WithTimeout(context.Background(), 30*time.Second)
	defer stop()
	if _, err := q.Enqueue(enqueueCtx, "integration", "retry", []byte(`{"id":1}`), asynq.MaxRetry(2)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-completed:
	case <-time.After(15 * time.Second):
		t.Fatal("retry was not consumed")
	}
	if attempts.Load() != 2 {
		t.Fatalf("retry attempts=%d", attempts.Load())
	}
	if _, err := q.Enqueue(enqueueCtx, "integration", "drain", nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("drain task was not consumed")
	}
	cancel()
	select {
	case <-workerDone:
		t.Fatal("worker stopped before in-flight task completed")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	select {
	case err := <-workerDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not shut down")
	}
	if _, err := q.Enqueue(context.Background(), "integration", "retry", nil); err == nil {
		t.Fatal("enqueue after shutdown succeeded")
	}
}

// Asynq may cancel a handler and stop tracking it before the handler returns.
// Drive the registered mux directly to control this race without a Redis timer.
func TestShutdownJoinsCancelledHandlers(t *testing.T) {
	q, err := New(Options{Addr: "127.0.0.1:1", Prefix: "go-web:test"})
	if err != nil {
		t.Fatal(err)
	}
	defer q.Shutdown()
	entered, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	err = q.Handle("drain", asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) error {
		close(entered)
		<-ctx.Done()
		<-release
		return ctx.Err()
	}))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	task := asynq.NewTask("go-web:test:drain", nil)
	go q.mux.ProcessTask(ctx, task)
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("handler did not start")
	}
	cancel()
	done := make(chan error, 1)
	go func() { done <- q.Shutdown() }()
	<-q.stop
	select {
	case <-done:
		t.Fatal("shutdown returned while cancelled handler was cleaning up")
	case <-time.After(50 * time.Millisecond):
	}
	unblock()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("shutdown did not finish")
	}
	if err := q.mux.ProcessTask(t.Context(), task); !errors.Is(err, context.Canceled) {
		t.Fatal("late handler entered after shutdown", err)
	}
}
