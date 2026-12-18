package mail

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"strings"
	"time"

	"go-web/server/internal/platform/cache"
	"go-web/server/internal/platform/jobqueue"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
)

const (
	QueueName        = "mail"
	QueueConcurrency = 5
	taskType         = "mail:send"
	maxAttempts      = 5
	taskTimeout      = 30 * time.Minute
	successAge       = 24 * time.Hour
	successCount     = 1_000
	failureAge       = 7 * 24 * time.Hour
	failureCount     = 5_000
	progressVersion  = 1
)

type Queue struct {
	smtp      *SMTP
	jobs      *jobqueue.Queue
	inspector *asynq.Inspector
	redis     redis.UniversalClient
	rateCache *cache.Client
	rateKey   string
	name      string
}

type EnqueueOptions struct {
	IdempotencyKey string
	Delay          time.Duration
}

type AcceptedRecipient struct {
	Recipient string `json:"recipient"`
	MessageID string `json:"messageId"`
}

type Progress struct {
	Version           int                 `json:"version"`
	Attempt           int                 `json:"attempt"`
	Pending           []string            `json:"pending,omitempty"`
	Accepted          []AcceptedRecipient `json:"accepted,omitempty"`
	PermanentRejected []RecipientFailure  `json:"permanentRejected,omitempty"`
	RetryExhausted    []RecipientFailure  `json:"retryExhausted,omitempty"`
}

type JobStatus struct {
	State    asynq.TaskState
	Progress *Progress
}

// NewQueue binds the mail producer and consumer to the same namespace. conn is
// the Asynq connection used by jobs. rateCache is the shared business Redis.
func NewQueue(smtp *SMTP, jobs *jobqueue.Queue, rateCache *cache.Client, conn asynq.RedisClientOpt, prefix string) (*Queue, error) {
	if smtp == nil || jobs == nil || rateCache == nil || conn.Addr == "" || conn.DB < 0 {
		return nil, errors.New("mail queue requires SMTP, Asynq, and Redis configuration")
	}
	rateKey, err := rateCache.Key(QueueName, "task-rate")
	if err != nil {
		return nil, err
	}
	if prefix == "" || rateKey != prefix+":"+QueueName+":task-rate" {
		return nil, errors.New("mail queue and Redis prefixes must match")
	}
	client, ok := conn.MakeRedisClient().(redis.UniversalClient)
	if !ok {
		return nil, errors.New("unsupported Asynq Redis client")
	}
	return &Queue{
		smtp: smtp, jobs: jobs, inspector: asynq.NewInspectorFromRedisClient(client),
		redis: client, rateCache: rateCache, rateKey: rateKey, name: prefix + ":" + QueueName,
	}, nil
}

func (q *Queue) Close() error { return q.redis.Close() }

// Register adds the mail handler to its dedicated worker when SMTP is enabled.
func (q *Queue) Register() error {
	if !q.smtp.Enabled() {
		return nil
	}
	return q.jobs.Handle(taskType, asynq.HandlerFunc(q.process))
}

// Enqueue treats an existing task with the same business key as a successful
// enqueue and returns its ID. The task keeps that ID through terminal retention.
func (q *Queue) Enqueue(ctx context.Context, message Message, opts EnqueueOptions) (string, error) {
	if !q.smtp.Enabled() {
		return "", ErrDisabled
	}
	if opts.Delay < 0 || (opts.IdempotencyKey != "" && strings.TrimSpace(opts.IdempotencyKey) == "") {
		return "", errors.New("invalid email enqueue options")
	}
	if _, err := validateMessage(message); err != nil {
		return "", err
	}
	data, err := json.Marshal(message)
	if err != nil {
		return "", err
	}
	options := []asynq.Option{asynq.MaxRetry(maxAttempts - 1), asynq.Timeout(taskTimeout), asynq.Retention(successAge)}
	if opts.Delay > 0 {
		options = append(options, asynq.ProcessIn(opts.Delay))
	}
	var id string
	if opts.IdempotencyKey != "" {
		id = fmt.Sprintf("mail-%x", sha256.Sum256([]byte(opts.IdempotencyKey)))
		options = append(options, asynq.TaskID(id))
	}
	info, err := q.jobs.Enqueue(ctx, QueueName, taskType, data, options...)
	if id != "" && errors.Is(err, asynq.ErrTaskIDConflict) {
		return id, nil
	}
	if err != nil {
		return "", err
	}
	return info.ID, nil
}

func (q *Queue) Status(id string) (JobStatus, error) {
	info, err := q.inspector.GetTaskInfo(q.name, id)
	if err != nil {
		return JobStatus{}, err
	}
	status := JobStatus{State: info.State}
	if len(info.Result) > 0 {
		var p Progress
		if err := json.Unmarshal(info.Result, &p); err != nil {
			return JobStatus{}, errors.New("invalid mail progress")
		}
		status.Progress = &p
	}
	return status, nil
}

func RetryDelay(retries int, _ error, _ *asynq.Task) time.Duration {
	// BullMQ calls the first retry exponent zero and subtracts up to 20 percent.
	base := 10 * time.Second * time.Duration(1<<min(max(retries, 0), maxAttempts-2))
	return base - time.Duration(rand.Int64N(int64(base/5)+1))
}

func (q *Queue) process(ctx context.Context, task *asynq.Task) error {
	if !q.smtp.Enabled() {
		return ErrDisabled
	}
	id, _ := asynq.GetTaskID(ctx)
	queue, _ := asynq.GetQueueName(ctx)
	if id == "" || queue != q.name {
		return fmt.Errorf("unexpected mail task source: %w", asynq.SkipRetry)
	}
	var message Message
	if err := json.Unmarshal(task.Payload(), &message); err != nil {
		return fmt.Errorf("invalid mail task payload: %w", asynq.SkipRetry)
	}
	v, err := validateMessage(message)
	if err != nil {
		return fmt.Errorf("invalid mail task payload: %w", asynq.SkipRetry)
	}
	info, err := q.inspector.GetTaskInfo(q.name, id)
	if err != nil {
		return errors.New("could not read mail task progress")
	}
	p, err := readProgress(v.recipients, info.Result)
	if err != nil {
		return fmt.Errorf("invalid mail task progress: %w", asynq.SkipRetry)
	}
	if len(p.Pending) == 0 {
		return p.deliveryError()
	}
	retries, _ := asynq.GetRetryCount(ctx)
	maxRetries, _ := asynq.GetMaxRetry(ctx)
	attemptLimit := min(maxRetries+1, maxAttempts)
	if p.Attempt >= attemptLimit {
		// Asynq can requeue an interrupted task without incrementing its retry
		// count. A persisted attempt still consumes one slot in the budget.
		for _, recipient := range p.Pending {
			p.RetryExhausted = append(p.RetryExhausted, RecipientFailure{Recipient: recipient})
		}
		p.Pending = nil
		if err := saveProgress(task, p); err != nil {
			return err
		}
		return p.deliveryError()
	}
	if err := q.waitForRate(ctx); err != nil {
		return err
	}
	messageData, err := compose(v, q.smtp.from, q.smtp.replyTo)
	if err != nil {
		return fmt.Errorf("could not compose mail message: %w", asynq.SkipRetry)
	}
	p.Attempt = min(max(p.Attempt+1, retries+1), attemptLimit)
	if err := saveProgress(task, p); err != nil {
		return err
	}
	for _, recipient := range append([]string(nil), p.Pending...) {
		if err := ctx.Err(); err != nil {
			return err
		}
		result, deliveryErr := q.smtp.send(ctx, messageData, []string{recipient})
		if len(result.Accepted) == 1 {
			p.Accepted = append(p.Accepted, AcceptedRecipient{Recipient: recipient, MessageID: result.MessageID})
			p.Pending = withoutRecipient(p.Pending, recipient)
		} else {
			failure, permanent := describeFailure(recipient, deliveryErr)
			switch {
			case permanent:
				p.PermanentRejected = append(p.PermanentRejected, failure)
				p.Pending = withoutRecipient(p.Pending, recipient)
			case p.Attempt >= attemptLimit:
				p.RetryExhausted = append(p.RetryExhausted, failure)
				p.Pending = withoutRecipient(p.Pending, recipient)
			}
		}
		// Save each outcome before sending to another address. Process death
		// between SMTP acknowledgement and this write may duplicate delivery.
		if err := saveProgress(task, p); err != nil {
			return err
		}
	}
	return p.deliveryError()
}

func (p Progress) deliveryError() error {
	if len(p.Pending) > 0 {
		return errors.New("mail recipients remain pending")
	}
	if len(p.PermanentRejected)+len(p.RetryExhausted) > 0 {
		return fmt.Errorf("mail delivery incomplete: %w", asynq.SkipRetry)
	}
	return nil
}

func saveProgress(task *asynq.Task, progress Progress) error {
	data, err := json.Marshal(progress)
	if err != nil {
		return errors.New("could not encode mail task progress")
	}
	if _, err := task.ResultWriter().Write(data); err != nil {
		return errors.New("could not save mail task progress")
	}
	return nil
}

func withoutRecipient(pending []string, address string) []string {
	for i, candidate := range pending {
		if candidate == address {
			return append(pending[:i], pending[i+1:]...)
		}
	}
	return pending
}

func readProgress(recipients []string, data []byte) (Progress, error) {
	if len(data) == 0 {
		return Progress{Version: progressVersion, Pending: recipients}, nil
	}
	var p Progress
	if err := json.Unmarshal(data, &p); err != nil || p.Version != progressVersion || p.Attempt < 1 {
		return Progress{}, errors.New("invalid mail progress version or attempt")
	}
	remaining := make(map[string]bool, len(recipients))
	for _, recipient := range recipients {
		remaining[recipient] = true
	}
	take := func(address string) bool {
		found := remaining[address]
		delete(remaining, address)
		return found
	}
	for _, address := range p.Pending {
		if !take(address) {
			return Progress{}, errors.New("invalid pending mail recipient")
		}
	}
	for _, accepted := range p.Accepted {
		if !take(accepted.Recipient) || accepted.MessageID == "" {
			return Progress{}, errors.New("invalid accepted mail recipient")
		}
	}
	for _, failures := range [][]RecipientFailure{p.PermanentRejected, p.RetryExhausted} {
		for _, failure := range failures {
			if !take(failure.Recipient) {
				return Progress{}, errors.New("invalid rejected mail recipient")
			}
		}
	}
	if len(remaining) != 0 {
		return Progress{}, errors.New("incomplete mail task progress")
	}
	return p, nil
}

// Only tasks which acquire a slot in the shared sliding window can start SMTP.
// Redis TIME makes the window independent of the worker machines' clocks.
var rateScript = redis.NewScript(`
local t = redis.call('TIME')
local now = tonumber(t[1]) * 1000000 + tonumber(t[2])
local window = 1000000
redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', now - window)
if redis.call('ZCARD', KEYS[1]) < 5 then
    redis.call('ZADD', KEYS[1], now, ARGV[1])
    redis.call('PEXPIRE', KEYS[1], 1001)
    return 0
end
local oldest = redis.call('ZRANGE', KEYS[1], 0, 0, 'WITHSCORES')
return math.max(1, tonumber(oldest[2]) + window - now)
`)

func (q *Queue) waitForRate(ctx context.Context) error {
	token := uuid.NewString()
	for {
		delay, err := rateScript.Run(ctx, q.rateCache.Redis(), []string{q.rateKey}, token).Int64()
		if err != nil {
			return errors.New("mail queue rate limiter unavailable")
		}
		if delay == 0 {
			return nil
		}
		timer := time.NewTimer(time.Duration(delay) * time.Microsecond)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		}
	}
}

// RunMaintenance applies the count and age retention limits while SMTP
// workers are running. Asynq also expires completed tasks using their retention.
func (q *Queue) RunMaintenance(ctx context.Context) {
	if !q.smtp.Enabled() {
		return
	}
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := q.prune(ctx, successCount, failureCount); err != nil && ctx.Err() == nil {
			slog.Warn("mail queue retention cleanup failed", "queue", q.name)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Asynq v0.26 stores the terminal queues as sorted sets. Its public Inspector
// can delete any non-active ID, so a list followed by DeleteTask could delete
// a new job reusing an expired ID. Check terminal state and remove atomically.
var pruneScript = redis.NewScript(`
local now = tonumber(redis.call('TIME')[1])
local prefix = ARGV[1]
local olderByAge = redis.call('ZCOUNT', KEYS[1], '-inf', now - tonumber(ARGV[2]))
local extraByCount = redis.call('ZCARD', KEYS[1]) - tonumber(ARGV[3])
local excess = math.min(256, math.max(olderByAge, extraByCount))
if excess <= 0 then return 0 end
local ids = redis.call('ZRANGE', KEYS[1], 0, excess - 1)
for _, id in ipairs(ids) do
    local key = prefix .. id
    local state = redis.call('HGET', key, 'state')
    if state and state ~= ARGV[4] then
        return redis.error_reply('unexpected Asynq terminal task state')
    end
end
for _, id in ipairs(ids) do
    redis.call('ZREM', KEYS[1], id)
    redis.call('DEL', prefix .. id)
end
return #ids
`)

func (q *Queue) prune(ctx context.Context, completedLimit, archivedLimit int) error {
	prefix := "asynq:{" + q.name + "}:"
	for _, policy := range []struct {
		state string
		age   int64
		limit int
	}{
		{"completed", 0, completedLimit}, // scores already encode the expiration time
		{"archived", int64(failureAge / time.Second), archivedLimit},
	} {
		for {
			n, err := pruneScript.Run(ctx, q.redis, []string{prefix + policy.state},
				prefix+"t:", policy.age, policy.limit, policy.state).Int64()
			if err != nil {
				return err
			}
			if n < 256 {
				break
			}
			if err := ctx.Err(); err != nil {
				return err
			}
		}
	}
	return nil
}
