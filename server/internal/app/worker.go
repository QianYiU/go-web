package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/hibiken/asynq"
	"golang.org/x/sync/errgroup"

	"go-web/server/internal/modules/audit"
	"go-web/server/internal/modules/scheduler/core"
	"go-web/server/internal/modules/scheduler/handlers"
	"go-web/server/internal/modules/scheduler/run"
	"go-web/server/internal/modules/scheduler/worker"
	"go-web/server/internal/platform/config"
	"go-web/server/internal/platform/health"
	"go-web/server/internal/platform/jobqueue"
)

// RunWorker keeps SMTP optional. The two consumers own independent concurrency,
// retry and shutdown policies. Neither may outlive the store or ID generator.
func (a *App) RunWorker(ctx context.Context, cfg config.Config) (err error) {
	// One connection per execution lock, one for dispatch, plus headroom
	// for transactions and the generator's reservation renewal.
	if cfg.Database.PoolMax < worker.QueueConcurrency+3 {
		return errors.New("DATABASE_POOL_MAX too small for scheduler locks and transactions")
	}
	r := cfg.Redis
	jobs, err := jobqueue.New(jobqueue.Options{
		Addr: r.Addr, Password: r.Password, DB: r.AsynqDB, Prefix: r.Prefix,
		Queues: map[string]int{core.QueueName: 1}, Concurrency: worker.QueueConcurrency,
		ShutdownTimeout: 30 * time.Second,
	})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, jobs.Shutdown()) }()
	if jobs.Ping() != nil {
		return errors.New("scheduler queue is unavailable")
	}
	probe := health.New(a.Store.Queries().CheckDatabase, health.Redis(a.Cache), a.IDs.Status)
	executor := handlers.New(a.Store, probe, run.New(a.Store), audit.New(a.Store, a.Policy, a.IDs))
	conn := asynq.RedisClientOpt{Addr: r.Addr, Password: r.Password, DB: r.AsynqDB}
	scheduler, err := worker.New(a.Store, a.IDs, jobs, executor, conn, r.Prefix, cfg.OutboxRetentionDays)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, scheduler.Close()) }()
	if err := scheduler.Register(); err != nil {
		return err
	}
	group, ctx := errgroup.WithContext(ctx)
	group.Go(func() error { scheduler.RunMaintenance(ctx); return nil })
	group.Go(func() error { return jobs.Run(ctx) })
	if a.smtp.Enabled() {
		group.Go(func() error { return a.RunMail(ctx) })
	}
	if cfg.WorkerHealthPort != 0 {
		group.Go(func() error { return workerProbe(ctx, cfg.WorkerHealthPort, probe, jobs) })
	}
	return group.Wait()
}

// Only the local container health check needs this endpoint.
func workerProbe(ctx context.Context, port int, probe *health.Service, jobs *jobqueue.Queue) error {
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) {
		if ctx.Err() != nil || !jobs.Running() || probe.Check(r.Context()).Status != "healthy" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 2 * time.Second, WriteTimeout: 3 * time.Second, IdleTimeout: 5 * time.Second}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		drain, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		return server.Shutdown(drain)
	}
}
