package mail

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"go-web/server/internal/platform/cache"
	"go-web/server/internal/platform/jobqueue"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
)

type mailRedisFixture struct {
	prefix          string
	conn            asynq.RedisClientOpt
	cache           *cache.Client
	shutdownTimeout time.Duration
}

func mailRedisForTest(t *testing.T) mailRedisFixture {
	t.Helper()
	addr := os.Getenv("GO_WEB_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("GO_WEB_TEST_REDIS_ADDR is unset")
	}
	queueDB, queueErr := strconv.Atoi(os.Getenv("GO_WEB_TEST_ASYNQ_REDIS_DB"))
	businessDB, businessErr := strconv.Atoi(os.Getenv("GO_WEB_TEST_REDIS_DB"))
	if queueErr != nil || businessErr != nil || queueDB < 0 || businessDB < 0 || queueDB == businessDB {
		t.Fatal("set distinct nonnegative Asynq and business Redis test database numbers")
	}
	password := os.Getenv("GO_WEB_TEST_REDIS_PASSWORD")
	prefix := "go-web:m1:" + uuid.NewString()
	t.Logf("mail Redis test prefix: %s", prefix)
	conn := asynq.RedisClientOpt{Addr: addr, Password: password, DB: queueDB}
	business, err := cache.New(cache.Options{Addr: addr, Password: password, DB: businessDB, Prefix: prefix})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		key, err := business.Key(QueueName, "task-rate")
		if err == nil {
			err = business.Redis().Del(ctx, key).Err()
		}
		if err := errors.Join(err, business.Close()); err != nil {
			t.Error(err)
		}

		inspector := asynq.NewInspector(conn)
		queueRedis := redis.NewClient(&redis.Options{Addr: addr, Password: password, DB: queueDB})
		for _, logical := range []string{QueueName, "schedule"} {
			queue := prefix + ":" + logical
			err := inspector.DeleteQueue(queue, true)
			if err != nil && !errors.Is(err, asynq.ErrQueueNotFound) {
				t.Error(err)
				continue
			}
			// Asynq v0.26 DeleteQueue leaves completed tasks and queue stats.
			var cursor uint64
			for {
				keys, next, err := queueRedis.Scan(ctx, cursor, "asynq:{"+queue+"}:*", 256).Result()
				if err == nil && len(keys) > 0 {
					err = queueRedis.Del(ctx, keys...).Err()
				}
				if err != nil {
					t.Error(err)
					break
				}
				if next == 0 {
					break
				}
				cursor = next
			}
		}
		if err := errors.Join(inspector.Close(), queueRedis.Close()); err != nil {
			t.Error(err)
		}
	})
	return mailRedisFixture{prefix: prefix, conn: conn, cache: business, shutdownTimeout: 3 * time.Second}
}

func (f mailRedisFixture) jobs(t *testing.T, logical string) *jobqueue.Queue {
	t.Helper()
	jobs, err := jobqueue.New(jobqueue.Options{
		Addr: f.conn.Addr, Password: f.conn.Password, DB: f.conn.DB, Prefix: f.prefix,
		Queues: map[string]int{logical: 1}, Concurrency: QueueConcurrency,
		ShutdownTimeout: f.shutdownTimeout, RetryDelay: RetryDelay,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := jobs.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	return jobs
}

func (f mailRedisFixture) queue(t *testing.T, s *SMTP) *Queue {
	t.Helper()
	jobs := f.jobs(t, QueueName)
	q, err := NewQueue(s, jobs, f.cache, f.conn, f.prefix)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := q.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := q.Register(); err != nil {
		t.Fatal(err)
	}
	return q
}

func runMailTestWorker(t *testing.T, jobs *jobqueue.Queue) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	var err error
	go func() {
		defer close(done)
		err = jobs.Run(ctx)
	}()
	stop := func() {
		t.Helper()
		cancel()
		select {
		case <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(6 * time.Second):
			t.Error("mail test worker did not stop")
		}
	}
	t.Cleanup(stop)
	return stop
}

func enqueueForTest(t *testing.T, q *Queue, message Message, opts EnqueueOptions) string {
	t.Helper()
	id, err := q.Enqueue(t.Context(), message, opts)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func waitMailState(t *testing.T, q *Queue, id string, state asynq.TaskState, attempt int) *Progress {
	t.Helper()
	var status JobStatus
	waitFor(t, 8*time.Second, func() bool {
		var err error
		status, err = q.Status(id)
		if err != nil {
			t.Fatal(err)
		}
		return status.State == state && status.Progress != nil && status.Progress.Attempt == attempt
	})
	return status.Progress
}

func TestMailRedisIntegrationPartialAfterWorkerReplacement(t *testing.T) {
	f := mailRedisForTest(t)
	const (
		to  = "first@example.test"
		cc  = "temporary@example.test"
		bcc = "private@example.test"
	)
	fake := startFakeSMTP(t, fakeSMTPOptions{
		recipient: func(address string, _ int) int {
			if address == bcc {
				return 550
			}
			return 250
		},
		data: func(address string, attempt int) int {
			if address == cc && attempt == 1 {
				return 451
			}
			return 250
		},
	})
	message := Message{To: []string{to}, Cc: []string{cc}, Bcc: []string{bcc}, Subject: "Test", Text: "TEST_BODY"}
	option := EnqueueOptions{IdempotencyKey: "mixed-result"}
	q := f.queue(t, smtpForTest(t, fake.options()))
	id := enqueueForTest(t, q, message, option)
	if duplicate := enqueueForTest(t, q, message, option); duplicate != id {
		t.Fatalf("pending duplicate returned %q, want %q", duplicate, id)
	}
	stop := runMailTestWorker(t, q.jobs)
	progress := waitMailState(t, q, id, asynq.TaskStateRetry, 1)
	denied := []RecipientFailure{{Recipient: bcc, Stage: "rcpt", ResponseCode: 550}}
	if !reflect.DeepEqual(progress.Pending, []string{cc}) ||
		len(progress.Accepted) != 1 || progress.Accepted[0].Recipient != to ||
		!reflect.DeepEqual(progress.PermanentRejected, denied) {
		t.Fatalf("unexpected first checkpoint: %+v", progress)
	}
	stop()

	replacement := f.queue(t, smtpForTest(t, fake.options()))
	// Promote the actual Redis retry after replacing the complete worker stack.
	if err := replacement.inspector.RunTask(replacement.name, id); err != nil {
		t.Fatal(err)
	}
	runMailTestWorker(t, replacement.jobs)
	finished := waitMailState(t, replacement, id, asynq.TaskStateArchived, 2)
	if len(finished.Pending) != 0 || len(finished.Accepted) != 2 || finished.Accepted[0] != progress.Accepted[0] ||
		finished.Accepted[1].Recipient != cc || !reflect.DeepEqual(finished.PermanentRejected, denied) ||
		len(finished.RetryExhausted) != 0 {
		t.Fatalf("unexpected terminal checkpoint: %+v", finished)
	}
	info, err := replacement.inspector.GetTaskInfo(replacement.name, id)
	if err != nil {
		t.Fatal(err)
	}
	if info.MaxRetry != 4 || info.Retried != 1 || info.LastErr == "" ||
		strings.Contains(info.LastErr, "PRIVATE_SMTP_DETAIL") || strings.Contains(info.LastErr, "example.test") ||
		strings.Contains(info.LastErr, "TEST_BODY") {
		t.Fatalf("unexpected terminal task metadata: %+v", info)
	}
	if duplicate := enqueueForTest(t, replacement, message, option); duplicate != id {
		t.Fatalf("archived duplicate returned %q, want %q", duplicate, id)
	}
	requests, deliveries, _, _ := fake.snapshot()
	if !reflect.DeepEqual(requests, []string{to, cc, bcc, cc}) || len(deliveries) != 2 {
		t.Fatalf("requests = %v, deliveries = %d", requests, len(deliveries))
	}
	for i, delivery := range deliveries {
		want := finished.Accepted[i]
		wire := smtpMessage(t, delivery.raw)
		if !reflect.DeepEqual(delivery.recipients, []string{want.Recipient}) ||
			wire.Header.Get("To") != to || wire.Header.Get("Cc") != cc ||
			wire.Header.Get("Message-ID") != want.MessageID || strings.Contains(delivery.raw, bcc) {
			t.Fatalf("unexpected envelope or headers on delivery %d: %v", i, wire.Header)
		}
	}
}

func TestMailRedisIntegrationRetriesExhausted(t *testing.T) {
	f := mailRedisForTest(t)
	fake := startFakeSMTP(t, fakeSMTPOptions{recipient: func(string, int) int { return 450 }})
	q := f.queue(t, smtpForTest(t, fake.options()))
	runMailTestWorker(t, q.jobs)
	const address = "retry@example.test"
	id := enqueueForTest(t, q, Message{To: []string{address}, Subject: "Retry", Text: "Local"}, EnqueueOptions{})
	for attempt := 1; attempt < 5; attempt++ {
		p := waitMailState(t, q, id, asynq.TaskStateRetry, attempt)
		if !reflect.DeepEqual(p.Pending, []string{address}) || len(p.RetryExhausted) != 0 {
			t.Fatalf("unexpected retry checkpoint: %+v", p)
		}
		if err := q.inspector.RunTask(q.name, id); err != nil {
			t.Fatal(err)
		}
	}
	p := waitMailState(t, q, id, asynq.TaskStateArchived, 5)
	if len(p.Pending) != 0 || !reflect.DeepEqual(p.RetryExhausted, []RecipientFailure{{Recipient: address, Stage: "rcpt", ResponseCode: 450}}) {
		t.Fatalf("unexpected exhaustion checkpoint: %+v", p)
	}
	requests, deliveries, _, _ := fake.snapshot()
	if len(requests) != 5 || len(deliveries) != 0 {
		t.Fatalf("requests = %v, deliveries = %d", requests, len(deliveries))
	}
}

func TestMailRedisIntegrationInterruptedAttemptsExhausted(t *testing.T) {
	f := mailRedisForTest(t)
	f.shutdownTimeout = 50 * time.Millisecond
	const accepted, pending = "accepted@example.test", "interrupted@example.test"
	started := make(chan int, maxAttempts+1)
	unblock := make(chan struct{})
	defer close(unblock)
	fake := startFakeSMTP(t, fakeSMTPOptions{data: func(address string, attempt int) int {
		if address == accepted {
			return 250
		}
		started <- attempt
		<-unblock
		return 0
	}})
	opts := fake.options()
	opts.SocketTimeout = 10 * time.Second
	transport := smtpForTest(t, opts)
	producer := f.queue(t, transport)
	message := Message{To: []string{accepted, pending}, Subject: "Interruption", Text: "Local"}
	enqueueOpts := EnqueueOptions{IdempotencyKey: "interrupted-attempts"}
	id := enqueueForTest(t, producer, message, enqueueOpts)
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		worker := f.queue(t, transport)
		stop := runMailTestWorker(t, worker.jobs)
		select {
		case got := <-started:
			if got != attempt {
				t.Fatalf("SMTP attempt = %d, want %d", got, attempt)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("SMTP attempt %d did not start", attempt)
		}
		stop()
		p := waitMailState(t, producer, id, asynq.TaskStatePending, attempt)
		if !reflect.DeepEqual(p.Pending, []string{pending}) || len(p.Accepted) != 1 || p.Accepted[0].Recipient != accepted {
			t.Fatalf("unexpected checkpoint after interruption %d: %+v", attempt, p)
		}
		if duplicate := enqueueForTest(t, producer, message, enqueueOpts); duplicate != id {
			t.Fatalf("duplicate returned %q, want %q", duplicate, id)
		}
	}
	worker := f.queue(t, transport)
	runMailTestWorker(t, worker.jobs)
	p := waitMailState(t, producer, id, asynq.TaskStateArchived, maxAttempts)
	if len(p.Pending) != 0 || !reflect.DeepEqual(p.RetryExhausted, []RecipientFailure{{Recipient: pending}}) {
		t.Fatalf("unexpected exhausted checkpoint: %+v", p)
	}
	requests, deliveries, _, _ := fake.snapshot()
	if len(requests) != maxAttempts+1 || len(deliveries) != 1 {
		t.Fatalf("unexpected SMTP requests = %v, deliveries = %d", requests, len(deliveries))
	}
}

func TestMailRedisIntegrationSharedRateLimit(t *testing.T) {
	f := mailRedisForTest(t)
	release := make(chan struct{})
	defer func() {
		if release != nil {
			close(release)
		}
	}()
	firstRequests, secondRequests := make(chan time.Time, 5), make(chan time.Time, 3)
	callback := func(requests chan<- time.Time) func(string, int) int {
		return func(string, int) int {
			requests <- time.Now()
			return 250
		}
	}
	first := startFakeSMTP(t, fakeSMTPOptions{dataGate: release, recipient: callback(firstRequests)})
	second := startFakeSMTP(t, fakeSMTPOptions{recipient: callback(secondRequests)})
	firstOpts := first.options()
	firstOpts.SocketTimeout = 10 * time.Second
	q1, q2 := f.queue(t, smtpForTest(t, firstOpts)), f.queue(t, smtpForTest(t, second.options()))
	message := Message{To: []string{"rate@example.test"}, Subject: "Rate", Text: "Local"}
	var ids []string
	for range 5 {
		ids = append(ids, enqueueForTest(t, q1, message, EnqueueOptions{}))
	}
	runMailTestWorker(t, q1.jobs)
	var earliest time.Time
	for range 5 {
		select {
		case stamp := <-firstRequests:
			if earliest.IsZero() || stamp.Before(earliest) {
				earliest = stamp
			}
		case <-time.After(5 * time.Second):
			t.Fatal("first mail worker failed to use its five concurrent slots")
		}
	}
	for _, id := range ids {
		status, err := q1.Status(id)
		if err != nil || status.State != asynq.TaskStateActive || status.Progress == nil ||
			!reflect.DeepEqual(status.Progress.Pending, message.To) || len(status.Progress.Accepted) != 0 {
			t.Fatalf("unexpected progress before acceptance: %+v, err = %v", status, err)
		}
	}
	// All first-worker tasks are still in DATA, so only the second worker
	// can consume the next batch. Its first SMTP command must wait for a slot.
	var secondIDs []string
	for range 3 {
		secondIDs = append(secondIDs, enqueueForTest(t, q2, message, EnqueueOptions{}))
	}
	runMailTestWorker(t, q2.jobs)
	for range 3 {
		select {
		case stamp := <-secondRequests:
			if elapsed := stamp.Sub(earliest); elapsed < 900*time.Millisecond {
				t.Fatalf("second worker reached SMTP after %v with five recent grants", elapsed)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("second mail worker never acquired a shared rate slot")
		}
	}
	for _, id := range secondIDs {
		waitMailState(t, q2, id, asynq.TaskStateCompleted, 1)
	}
	// Let the first worker complete and verify every task was delivered once.
	close(release)
	release = nil
	for _, id := range ids {
		waitMailState(t, q1, id, asynq.TaskStateCompleted, 1)
	}
	_, firstDelivered, _, _ := first.snapshot()
	_, secondDelivered, _, _ := second.snapshot()
	if len(firstDelivered) != 5 || len(secondDelivered) != 3 {
		t.Fatalf("delivered %d at first worker and %d at second worker", len(firstDelivered), len(secondDelivered))
	}
}

func TestMailRedisIntegrationTerminalRetention(t *testing.T) {
	f := mailRedisForTest(t)
	fake := startFakeSMTP(t, fakeSMTPOptions{recipient: func(address string, _ int) int {
		if address == "failure@example.test" {
			return 550
		}
		return 250
	}})
	smtp := smtpForTest(t, fake.options())
	q := f.queue(t, smtp)
	stop := runMailTestWorker(t, q.jobs)
	for _, policy := range []struct {
		terminal asynq.TaskState
		bucket   string
		address  string
		age      time.Duration
		limit    int
	}{
		{asynq.TaskStateCompleted, "completed", "success@example.test", 24 * time.Hour, 1000},
		{asynq.TaskStateArchived, "archived", "failure@example.test", 7 * 24 * time.Hour, 5000},
	} {
		message := Message{To: []string{policy.address}, Subject: "Retention", Text: "Local"}
		ageKey := EnqueueOptions{IdempotencyKey: policy.bucket + "-age"}
		countKey := EnqueueOptions{IdempotencyKey: policy.bucket + "-count"}
		ageID := enqueueForTest(t, q, message, ageKey)
		countID := enqueueForTest(t, q, message, countKey)
		waitMailState(t, q, ageID, policy.terminal, 1)
		waitMailState(t, q, countID, policy.terminal, 1)
		if duplicate := enqueueForTest(t, q, message, ageKey); duplicate != ageID {
			t.Fatalf("terminal duplicate returned %q, want %q", duplicate, ageID)
		}
		ctx := t.Context()
		prefix := "asynq:{" + q.name + "}:"
		terminalKey := prefix + policy.bucket
		now, err := q.redis.Time(ctx).Result()
		if err != nil {
			t.Fatal(err)
		}
		score := float64(now.Unix())
		expired := float64(now.Add(-policy.age - time.Minute).Unix())
		if policy.terminal == asynq.TaskStateCompleted {
			score = float64(now.Add(policy.age).Unix())
			expired = float64(now.Add(-time.Minute).Unix())
			task, err := q.inspector.GetTaskInfo(q.name, ageID)
			if err != nil || task.Retention != policy.age {
				t.Fatalf("completed task retention = %v, err = %v", task, err)
			}
		}
		if err := q.redis.ZAdd(ctx, terminalKey,
			redis.Z{Member: ageID, Score: expired}, redis.Z{Member: countID, Score: score - 60},
		).Err(); err != nil {
			t.Fatal(err)
		}
		if err := q.prune(ctx, successCount, failureCount); err != nil {
			t.Fatal(err)
		}
		if _, err := q.Status(ageID); !errors.Is(err, asynq.ErrTaskNotFound) {
			t.Fatalf("age retention left expired %s task: %v", policy.bucket, err)
		}
		// Seed recent terminal members in this random queue to reach the real
		// production count without sending thousands of SMTP messages.
		_, err = q.redis.Pipelined(ctx, func(pipe redis.Pipeliner) error {
			members := make([]redis.Z, 0, policy.limit)
			for i := range policy.limit {
				id := fmt.Sprintf("recent-%s-%d", policy.bucket, i)
				members = append(members, redis.Z{Member: id, Score: score})
				pipe.HSet(ctx, prefix+"t:"+id, "state", policy.bucket)
			}
			pipe.ZAdd(ctx, terminalKey, members...)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := q.prune(ctx, successCount, failureCount); err != nil {
			t.Fatal(err)
		}
		if n, err := q.redis.ZCard(ctx, terminalKey).Result(); err != nil || n != int64(policy.limit) {
			t.Fatalf("%s count = %d, want %d, err = %v", policy.bucket, n, policy.limit, err)
		}
		if _, err := q.Status(countID); !errors.Is(err, asynq.ErrTaskNotFound) {
			t.Fatalf("count retention left the oldest %s task: %v", policy.bucket, err)
		}
	}
	stop()
	producer := f.queue(t, smtp)
	message := Message{To: []string{"new@example.test"}, Subject: "Reuse", Text: "Local"}
	for _, key := range []string{"completed-age", "completed-count", "archived-age", "archived-count"} {
		id := enqueueForTest(t, producer, message, EnqueueOptions{IdempotencyKey: key, Delay: time.Minute})
		if status, err := producer.Status(id); err != nil || status.State != asynq.TaskStateScheduled || status.Progress != nil {
			t.Fatalf("could not reuse pruned business key: status = %+v, err = %v", status, err)
		}
	}
}

func TestMailRedisIntegrationDisabledKeepsOtherConsumerAvailable(t *testing.T) {
	f := mailRedisForTest(t)
	q := f.queue(t, smtpForTest(t, SMTPOptions{}))
	if _, err := q.Enqueue(t.Context(), Message{}, EnqueueOptions{}); !errors.Is(err, ErrDisabled) {
		t.Fatalf("disabled queue returned %v", err)
	}
	// An SMTP-disabled registration leaves the mail worker without a handler.
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if err := q.jobs.Run(ctx); err == nil {
		t.Fatal("disabled mail worker registered a consumer")
	}
	scheduled := f.jobs(t, "schedule")
	processed := make(chan struct{}, 1)
	if err := scheduled.Handle("test", asynq.HandlerFunc(func(context.Context, *asynq.Task) error {
		processed <- struct{}{}
		return nil
	})); err != nil {
		t.Fatal(err)
	}
	runMailTestWorker(t, scheduled)
	if _, err := scheduled.Enqueue(t.Context(), "schedule", "test", nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-processed:
	case <-time.After(5 * time.Second):
		t.Fatal("scheduled test task did not run while SMTP was disabled")
	}
}

func TestMailRetryDelay(t *testing.T) {
	for retry, baseSeconds := range []int{10, 20, 40, 80} {
		base := time.Duration(baseSeconds) * time.Second
		for range 20 {
			if delay := RetryDelay(retry, nil, nil); delay < base*4/5 || delay > base {
				t.Fatalf("retry %d delay %v is outside its jitter range", retry, delay)
			}
		}
	}
}
