// Package worker schedules durable runs in PostgreSQL and delivers them via Asynq.
package worker

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/hibiken/asynq"

	"go-web/server/internal/modules/scheduler/core"
	"go-web/server/internal/modules/scheduler/run"
	"go-web/server/internal/platform/jobqueue"
	"go-web/server/internal/platform/store"
)

const QueueConcurrency = 5

type Executor interface {
	Execute(context.Context, core.Claim) (json.RawMessage, error)
}

type Worker struct {
	store         *store.Store
	writer        core.Writer
	runs          *run.Service
	jobs          *jobqueue.Queue
	executor      Executor
	inspector     *asynq.Inspector
	queue         string
	retentionDays int32
}

func New(s *store.Store, ids core.IDs, jobs *jobqueue.Queue, executor Executor, conn asynq.RedisClientOpt, prefix string, retentionDays int) (*Worker, error) {
	if s == nil || ids == nil || jobs == nil || executor == nil || conn.Addr == "" || conn.DB < 0 || prefix == "" || retentionDays < 1 || retentionDays > 3650 {
		return nil, errors.New("invalid scheduler worker configuration")
	}
	return &Worker{
		store: s, writer: core.Writer{IDs: ids}, runs: run.New(s), jobs: jobs, executor: executor,
		inspector: asynq.NewInspector(conn), queue: prefix + ":" + core.QueueName, retentionDays: int32(retentionDays),
	}, nil
}

func (w *Worker) Close() error { return w.inspector.Close() }

func (w *Worker) Register() error {
	return w.jobs.Handle(core.ExecuteTask, asynq.HandlerFunc(w.process))
}

// RunMaintenance joins every loop before returning. A slow Redis delivery
// must not stop the database clock from creating new execution snapshots.
func (w *Worker) RunMaintenance(ctx context.Context) {
	var group sync.WaitGroup
	group.Go(func() { every(ctx, time.Second, "schedule", w.schedule) })
	group.Go(func() { every(ctx, time.Hour, "retention", w.clean) })
	var nextCheck time.Time
	every(ctx, core.DispatchInterval, "delivery", func(ctx context.Context) error {
		_, err := w.store.TryWithSessionLock(ctx, core.DispatchLock, func(ctx context.Context) error {
			err := w.dispatch(ctx)
			if ctx.Err() == nil && !time.Now().Before(nextCheck) {
				nextCheck = time.Now().Add(core.ReconcileInterval)
				err = errors.Join(err, w.reconcile(ctx))
			}
			return err
		})
		return err
	})
	group.Wait()
}

func every(ctx context.Context, interval time.Duration, name string, fn func(context.Context) error) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := fn(ctx); err != nil && ctx.Err() == nil {
			// Avoid publishing database diagnostics, task payloads or Redis credentials.
			slog.Error("scheduler maintenance failed", "operation", name)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
