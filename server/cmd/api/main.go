package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"go-web/server/internal/app"
	"go-web/server/internal/platform/config"
)

func main() {
	if err := run(); err != nil {
		slog.Error("API stopped", "error", err)
		os.Exit(1)
	}
}

func run() (err error) {
	cfg, err := app.Load(config.API)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	a, err := app.Open(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, a.Close()) }()

	gin.SetMode(gin.ReleaseMode)
	router, err := a.Router(cfg, a.Store.Queries().CheckDatabase)
	if err != nil {
		return err
	}
	server := &http.Server{
		Addr:              cfg.HTTP.Addr,
		Handler:           router,
		ReadHeaderTimeout: cfg.HTTP.ReadHeaderTimeout,
		ReadTimeout:       cfg.HTTP.ReadTimeout,
		WriteTimeout:      cfg.HTTP.WriteTimeout,
		IdleTimeout:       cfg.HTTP.IdleTimeout,
	}

	// Signal cancellation stops admission first. Give existing requests their
	// own lifetime so they can finish transactions and write audit records.
	requests, cancelRequests := context.WithCancel(context.Background())
	defer cancelRequests()
	server.BaseContext = func(net.Listener) context.Context { return requests }
	errs := make(chan error, 1)
	go func() {
		slog.Info("starting API", "addr", server.Addr)
		errs <- server.ListenAndServe()
	}()

	select {
	case err = <-errs:
		// A listener failure can also leave active handlers behind.
		err = fmt.Errorf("serve HTTP: %w", err)
	case <-ctx.Done():
	}
	return errors.Join(err, drain(server, cancelRequests, cfg.HTTP.WriteTimeout))
}

// The grace period bounds normal processing, not cleanup. Shutdown with an
// expired context would return while handlers still use the node and pool.
func drain(server *http.Server, cancelRequests context.CancelFunc, grace time.Duration) error {
	timer := time.AfterFunc(grace, cancelRequests)
	defer timer.Stop()
	return server.Shutdown(context.Background())
}
