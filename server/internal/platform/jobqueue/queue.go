// Package jobqueue owns Asynq producers and workers for one application prefix.
package jobqueue

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/hibiken/asynq"
)

type Options struct {
	Addr            string
	Password        string
	DB              int
	Prefix          string
	Concurrency     int
	Queues          map[string]int // logical queue name to priority
	ShutdownTimeout time.Duration
	RetryDelay      asynq.RetryDelayFunc
}

type Queue struct {
	client   *asynq.Client
	server   *asynq.Server
	mux      *asynq.ServeMux
	conn     asynq.RedisClientOpt
	config   asynq.Config
	prefix   string
	queues   map[string]struct{}
	mu       sync.RWMutex
	running  bool
	closed   bool
	drained  bool
	inFlight sync.WaitGroup
	handlers map[string]struct{}
	stop     chan struct{}
	stopped  chan struct{}
}

// New does not connect to Redis. The Asynq DB must differ from the business
// Redis DB; callers validate that relationship when assembling both clients.
func New(opts Options) (*Queue, error) {
	if strings.TrimSpace(opts.Addr) == "" || opts.DB < 0 || !validName(opts.Prefix) {
		return nil, errors.New("jobqueue requires Redis address, nonnegative DB, and safe prefix")
	}
	if opts.Concurrency < 0 || opts.ShutdownTimeout < 0 {
		return nil, errors.New("invalid worker configuration")
	}
	if opts.Concurrency == 0 {
		opts.Concurrency = 5
	}
	if len(opts.Queues) == 0 {
		opts.Queues = map[string]int{"default": 1}
	}
	queues := make(map[string]int, len(opts.Queues))
	known := make(map[string]struct{}, len(opts.Queues))
	for name, priority := range opts.Queues {
		if !validName(name) || priority <= 0 {
			return nil, fmt.Errorf("invalid job queue %q", name)
		}
		queues[opts.Prefix+":"+name] = priority
		known[name] = struct{}{}
	}
	conn := asynq.RedisClientOpt{Addr: opts.Addr, Password: opts.Password, DB: opts.DB}
	return &Queue{
		client:   asynq.NewClient(conn),
		conn:     conn,
		config:   asynq.Config{Concurrency: opts.Concurrency, Queues: queues, ShutdownTimeout: opts.ShutdownTimeout, RetryDelayFunc: opts.RetryDelay},
		mux:      asynq.NewServeMux(),
		prefix:   opts.Prefix,
		queues:   known,
		handlers: make(map[string]struct{}),
		stop:     make(chan struct{}),
		stopped:  make(chan struct{}),
	}, nil
}

func validName(name string) bool {
	if name == "" || strings.Contains(name, "..") {
		return false
	}
	for _, r := range name {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == ':' || r == '.' {
			continue
		}
		return false
	}
	return true
}

// Enqueue uses a configured logical queue. Conflicting asynq.Queue options are
// overridden by the final namespace option, so callers cannot escape this queue.
func (q *Queue) Enqueue(ctx context.Context, queue, taskType string, payload []byte, opts ...asynq.Option) (*asynq.TaskInfo, error) {
	q.mu.RLock()
	defer q.mu.RUnlock()
	if q.closed {
		return nil, errors.New("jobqueue closed")
	}
	if _, ok := q.queues[queue]; !ok || !validName(taskType) {
		return nil, errors.New("unknown queue or invalid task type")
	}
	options := append(append([]asynq.Option(nil), opts...), asynq.Queue(q.prefix+":"+queue))
	return q.client.EnqueueContext(ctx, asynq.NewTask(q.prefix+":"+taskType, payload), options...)
}

// Handle registers a handler before Run. A handler error triggers Asynq retry.
func (q *Queue) Handle(taskType string, handler asynq.Handler) error {
	if !validName(taskType) || handler == nil {
		return errors.New("invalid task handler")
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.running || q.closed {
		return errors.New("worker already started or closed")
	}
	if _, exists := q.handlers[taskType]; exists {
		return fmt.Errorf("duplicate task handler %q", taskType)
	}
	fullType := q.prefix + ":" + taskType
	q.mux.Handle(fullType, asynq.HandlerFunc(func(ctx context.Context, task *asynq.Task) error {
		if task.Type() != fullType {
			return fmt.Errorf("unexpected task type %q", task.Type())
		}
		q.mu.RLock()
		if q.drained {
			q.mu.RUnlock()
			return context.Canceled
		}
		q.inFlight.Add(1)
		q.mu.RUnlock()
		defer q.inFlight.Done()
		return handler.ProcessTask(ctx, task)
	}))
	q.handlers[taskType] = struct{}{}
	return nil
}

// Run starts consumers, waits for cancellation, then drains in-flight work.
func (q *Queue) Run(ctx context.Context) error {
	q.mu.Lock()
	if q.running || q.closed {
		q.mu.Unlock()
		return errors.New("worker already started or closed")
	}
	if len(q.handlers) == 0 {
		q.mu.Unlock()
		return errors.New("worker has no handlers")
	}
	q.server = asynq.NewServer(q.conn, q.config)
	q.running = true
	err := q.server.Start(q.mux)
	q.mu.Unlock()
	if err != nil {
		_ = q.Shutdown()
		return err
	}
	select {
	case <-ctx.Done():
		_ = q.Shutdown()
	case <-q.stop:
		<-q.stopped
	}
	return nil
}

// Shutdown drains the worker and closes its producer. Call after cancelling
// Run's context, or directly for a producer-only process.
func (q *Queue) Shutdown() error {
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		<-q.stopped
		return nil
	}
	q.closed = true
	close(q.stop)
	running := q.running
	q.mu.Unlock()
	if running {
		q.server.Shutdown()
	}
	// Asynq can requeue a task on timeout and return before its cancelled
	// handler has unwound. Seal admission before joining those goroutines.
	q.mu.Lock()
	q.drained = true
	q.mu.Unlock()
	q.inFlight.Wait()
	err := q.client.Close()
	close(q.stopped)
	return err
}

func (q *Queue) Ping() error { return q.client.Ping() }

// Running reports that Asynq has started and has not begun draining.
func (q *Queue) Running() bool {
	q.mu.RLock()
	defer q.mu.RUnlock()
	return q.running && !q.closed
}
