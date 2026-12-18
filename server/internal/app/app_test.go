package app_test

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"go-web/server/internal/app"
	"go-web/server/internal/platform/config"
	"go-web/server/internal/platform/mail"
	"go-web/server/internal/testutil"
)

// The commands open their own pools, so propagate only the fixture's private
// schema, never the test database's default search path.
func testDSN(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	dsn := os.Getenv("GO_WEB_TEST_DATABASE_URL")
	schema := pool.Config().ConnConfig.RuntimeParams["search_path"]
	if !strings.HasPrefix(schema, "go_test_") {
		t.Fatal("missing test schema")
	}
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		u, err := url.Parse(dsn)
		if err != nil {
			t.Fatal("invalid test URL")
		}
		q := u.Query()
		q.Set("search_path", schema)
		u.RawQuery = q.Encode()
		return u.String()
	}
	return dsn + " search_path=" + schema
}

func TestRuntime(t *testing.T) {
	pool := testutil.NewPostgres(t)
	ctx := t.Context()
	cfg, err := config.Parse(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	cfg.Database.URL = testDSN(t, pool)
	cfg.Redis.Addr = "127.0.0.1:1" // Disabled SMTP must not require Redis or a worker.
	a, err := app.Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := func() (err error) {
		defer func() { err = errors.Join(err, a.Close()) }()
		if _, err := a.IDs.NextID(); err != nil {
			return err
		}
		if err := a.RunMail(ctx); err != nil {
			return err
		}
		if a.ResetSender.Enabled() {
			return errors.New("reset sender enabled")
		}
		if _, err := a.Mail.Enqueue(ctx, mail.Message{}, mail.EnqueueOptions{}); !errors.Is(err, mail.ErrDisabled) {
			return errors.New("SMTP disabled but mail accepted")
		}
		return nil
	}(); err != nil {
		t.Fatal(err)
	}
	if a.IDs.Status().Status != "down" {
		t.Fatal("closed runtime can issue IDs")
	}
	// A startup failure after registration must not strand the owner.
	cfg.Snowflake.WorkerID = 2
	cfg.SMTP.Enabled = true
	cfg.SMTP.VerifyOnStartup = true
	cfg.SMTP.Host = "127.0.0.1"
	cfg.SMTP.Port = 1
	cfg.SMTP.FromEmail = "test@example.org"
	if failed, err := app.Open(ctx, cfg); err == nil {
		_ = failed.Close()
		t.Fatal("SMTP verification unexpectedly succeeded")
	}
	var released int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM snowflake_nodes WHERE owner_token IS NULL AND released_at IS NOT NULL AND reserved_until IS NOT NULL").Scan(&released); err != nil || released != 2 {
		t.Fatal("unreleased node", released, err)
	}
}

func TestCancelledStartup(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	cfg, err := config.Parse(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	cfg.Database.URL = "postgres://127.0.0.1:1/invalid?sslmode=disable"
	if a, err := app.Open(ctx, cfg); err == nil {
		_ = a.Close()
		t.Fatal("cancelled startup succeeded")
	}
}
