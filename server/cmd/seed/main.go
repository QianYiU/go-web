// Command seed initializes an empty database or provisions an explicit cleanup task.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/joho/godotenv"

	"go-web/server/internal/platform/config"
	"go-web/server/internal/platform/snowflake"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/seed"
	"go-web/server/internal/shared/password"
)

var usage = errors.New("usage: seed [register-auth-session-cleanup | register-log-cleanup]")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(1)
	}
}

func parse(args []string) (string, error) {
	if len(args) == 0 {
		return "", nil
	}
	if len(args) == 1 && (args[0] == seed.AuthSessionCleanupCommand || args[0] == seed.LogCleanupCommand) {
		return args[0], nil
	}
	return "", usage
}

func run(ctx context.Context, args []string, out io.Writer) (result error) {
	command, err := parse(args)
	if err != nil {
		return err
	}
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("cannot load .env")
	}
	cfg, err := config.LoadFor(config.Seed)
	if err != nil {
		return err
	}
	pool, err := store.OpenPool(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer pool.Close()
	storage := store.New(pool)
	ids, err := snowflake.Open(ctx, snowflake.Config(cfg.Snowflake), storage)
	if err != nil {
		return fmt.Errorf("open Snowflake node: %w", err)
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := ids.Close(cleanupCtx); err != nil {
			result = errors.Join(result, fmt.Errorf("close Snowflake node: %w", err))
		}
	}()

	seeder := seed.New(storage, ids, password.WriteMode(cfg.PasswordHashWriteMode))
	var outcome any
	switch command {
	case seed.AuthSessionCleanupCommand:
		outcome, err = seeder.RegisterAuthSessionCleanup(ctx)
	case seed.LogCleanupCommand:
		outcome, err = seeder.RegisterLogCleanup(ctx)
	default:
		outcome, err = seeder.Initialize(ctx, seed.LoadSettings(cfg.Environment))
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(outcome)
}
