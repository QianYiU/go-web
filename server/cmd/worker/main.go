package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"go-web/server/internal/app"
	"go-web/server/internal/platform/config"
)

func main() {
	if err := run(); err != nil {
		slog.Error("worker stopped", "error", err)
		os.Exit(1)
	}
}

func run() (err error) {
	cfg, err := app.Load(config.Worker)
	if err != nil {
		return err
	}
	// Mail is the only registered consumer until T3 adds scheduled tasks.
	if !cfg.SMTP.Enabled {
		slog.Info("SMTP disabled, no active consumers")
		return nil
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	a, err := app.Open(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, a.Close()) }()
	slog.Info("starting mail worker")
	return a.RunMail(ctx)
}
