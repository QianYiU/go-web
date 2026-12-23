// Package app assembles the dependencies shared by API and worker processes.
package app

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"

	"go-web/server/internal/modules/iam/account"
	"go-web/server/internal/modules/iam/role"
	"go-web/server/internal/modules/system/sysconfig"
	"go-web/server/internal/platform/cache"
	"go-web/server/internal/platform/config"
	"go-web/server/internal/platform/filestore"
	"go-web/server/internal/platform/jobqueue"
	"go-web/server/internal/platform/logging"
	"go-web/server/internal/platform/mail"
	"go-web/server/internal/platform/snowflake"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/password"
	"go-web/server/internal/shared/security"
)

type App struct {
	Store       *store.Store
	IDs         *snowflake.Generator
	Cache       *cache.Client
	Mail        *mail.Queue
	ResetSender *mail.ResetSender
	Audit       *auditwrite.Writer
	Policy      *security.Policy
	Passwords   *password.Hasher
	Accounts    *account.Service
	Roles       *role.Service
	Configs     *sysconfig.Service

	uploads     *filestore.Store
	stopUploads context.CancelFunc
	uploadsDone chan struct{}
	pool        *pgxpool.Pool
	smtp        *mail.SMTP
	queue       *jobqueue.Queue
}

func Load(process config.Process) (config.Config, error) {
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return config.Config{}, errors.New("cannot load .env, check file permissions and syntax")
	}
	cfg, err := config.LoadFor(process)
	if err != nil {
		return cfg, err
	}
	if process == config.API {
		if err = cfg.PrepareAPI(); err != nil {
			return cfg, err
		}
	}
	logger, err := logging.New(cfg.Logging)
	if err != nil {
		return cfg, err
	}
	slog.SetDefault(logger)
	return cfg, nil
}

func Open(ctx context.Context, cfg config.Config) (_ *App, err error) {
	a := new(App)
	defer func() {
		if err != nil {
			err = errors.Join(err, a.Close())
		}
	}()
	mode, err := password.ParseWriteMode(cfg.PasswordHashWriteMode)
	if err != nil {
		return nil, err
	}
	a.Passwords = password.NewHasher(mode)
	a.pool, err = store.OpenPool(ctx, cfg.Database)
	if err != nil {
		return nil, err
	}
	a.Store = store.New(a.pool)
	a.IDs, err = snowflake.Open(ctx, snowflake.Config(cfg.Snowflake), a.Store)
	if err != nil {
		var code snowflake.Code
		if errors.As(err, &code) {
			slog.Error("cannot acquire Snowflake node, check database migrations and node status", "code", string(code), "datacenter", cfg.Snowflake.DatacenterID, "worker", cfg.Snowflake.WorkerID)
		}
		return nil, err
	}
	a.Audit = auditwrite.New(a.Store, a.IDs)
	a.Policy = security.New(a.Store, a.Audit)
	a.Accounts = account.New(a.Store, a.IDs, a.Passwords, a.Audit)
	a.Roles = role.New(a.Store, a.Policy, a.IDs)
	a.Configs = sysconfig.New(a.Store, a.Policy, a.IDs)
	r := cfg.Redis
	a.Cache, err = cache.New(cache.Options{Addr: r.Addr, Password: r.Password, DB: r.DB, Prefix: r.Prefix})
	if err != nil {
		return nil, err
	}
	a.smtp, err = mail.NewSMTP(cfg.SMTP)
	if err != nil {
		return nil, err
	}
	if err := a.smtp.VerifyStartup(ctx); err != nil {
		slog.Error("SMTP startup verification failed")
		return nil, errors.New("SMTP startup verification failed")
	}
	a.ResetSender = mail.NewResetSender(a.smtp, slog.Default())
	a.queue, err = jobqueue.New(jobqueue.Options{
		Addr: r.Addr, Password: r.Password, DB: r.AsynqDB, Prefix: r.Prefix,
		Queues: map[string]int{mail.QueueName: 1}, Concurrency: mail.QueueConcurrency,
		RetryDelay: mail.RetryDelay, ShutdownTimeout: 30 * time.Second,
	})
	if err != nil {
		return nil, err
	}
	conn := asynq.RedisClientOpt{Addr: r.Addr, Password: r.Password, DB: r.AsynqDB}
	a.Mail, err = mail.NewQueue(a.smtp, a.queue, a.Cache, conn, r.Prefix)
	if err != nil {
		return nil, err
	}
	return a, nil
}

// RunMail runs maintenance only on consumers. Stop it before closing the
// Inspector and its Redis connection, even if consumer startup fails.
func (a *App) RunMail(ctx context.Context) error {
	if !a.smtp.Enabled() {
		return nil
	}
	if err := a.Mail.Register(); err != nil {
		return err
	}
	if err := a.queue.Ping(); err != nil {
		return errors.New("mail queue is unavailable")
	}
	ctx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.Mail.RunMaintenance(ctx)
	}()
	err := a.queue.Run(ctx)
	stop()
	<-done
	return err
}

// Close drains pending deliveries before releasing the node and pool. Each
// cleanup has its own deadline, independent of signal cancellation.
func (a *App) Close() (err error) {
	if a.stopUploads != nil {
		a.stopUploads()
		<-a.uploadsDone
		err = errors.Join(err, a.uploads.Close())
	}
	if a.ResetSender != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		err = a.ResetSender.Shutdown(ctx)
		cancel()
	}
	if a.queue != nil {
		err = errors.Join(err, a.queue.Shutdown())
	}
	if a.Mail != nil {
		err = errors.Join(err, a.Mail.Close())
	}
	if a.smtp != nil {
		a.smtp.Close()
	}
	if a.Cache != nil {
		err = errors.Join(err, a.Cache.Close())
	}
	if a.IDs != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if releaseErr := a.IDs.Close(ctx); releaseErr != nil {
			slog.Error("Snowflake release unconfirmed, check node status before restarting")
			err = errors.Join(err, releaseErr)
		}
		cancel()
	}
	if a.pool != nil {
		a.pool.Close()
	}
	return err
}
