package store_test

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"go-web/server/internal/platform/config"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/testutil"
)

func TestOpenPool(t *testing.T) {
	cfg := config.Database{PoolMax: 11, StatementTimeout: 1234 * time.Millisecond}
	pool, err := store.OpenPool(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	params := pool.Config().ConnConfig.RuntimeParams
	if pool.Config().MaxConns != 11 || params["statement_timeout"] != "1234" || params["timezone"] != "UTC" {
		t.Fatal("unexpected connection configuration")
	}
	cfg.URL = "postgres://user:secret@host:%XX"
	if _, err := store.OpenPool(t.Context(), cfg); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatal("invalid connection URL should fail without leaking credentials")
	}
}

func TestSessionLockConnectionLost(t *testing.T) {
	// Only disconnect the client socket belonging to this test's lock.
	cfg := testutil.NewPostgres(t).Config()
	cfg.MaxConns = 2
	var socket net.Conn
	cfg.PrepareConn = func(_ context.Context, c *pgx.Conn) (bool, error) {
		socket = c.PgConn().Conn()
		return true, nil
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	s := store.New(pool)
	const key = 72868739462
	entered, err := s.TryWithSessionLock(ctx, key, func(locked context.Context) error {
		if err := socket.Close(); err != nil {
			return err
		}
		<-locked.Done()
		return locked.Err()
	})
	if !entered || !errors.Is(err, context.Canceled) || ctx.Err() != nil {
		t.Fatalf("connection loss did not cancel the callback: entered=%t err=%v", entered, err)
	}
	if err := s.WithSessionLock(ctx, key, func(context.Context) error { return nil }); err != nil {
		t.Fatal("unable to take the released lock on a fresh connection", err)
	}
}
