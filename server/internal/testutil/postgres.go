// Package testutil provides isolated integration-test fixtures.
package testutil

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"go-web/server/db/migrations"
)

// NewPostgres applies all embedded migrations to a new private schema. No
// connection in the returned pool falls back to the database's public schema.
func NewPostgres(t testing.TB) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("GO_WEB_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("GO_WEB_TEST_DATABASE_URL is unset")
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil || !strings.Contains(strings.ToLower(cfg.ConnConfig.Database), "test") {
		t.Fatal("GO_WEB_TEST_DATABASE_URL must point to a dedicated test database")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	admin, err := pgx.ConnectConfig(ctx, cfg.ConnConfig.Copy())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	var random [12]byte
	rand.Read(random[:])
	schema := "go_test_" + hex.EncodeToString(random[:])
	ident := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+ident); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+ident+" CASCADE"); err != nil {
			t.Errorf("drop test schema: %v", err)
		}
	})
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	cfg.ConnConfig.RuntimeParams["timezone"] = "UTC"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	conn := stdlib.OpenDBFromPool(pool)
	defer conn.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, conn, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatal(err)
	}
	return pool
}

// PostgresDSN lets child processes connect only to the fixture's private
// schema, never the test database's default search path.
func PostgresDSN(t testing.TB, pool *pgxpool.Pool) string {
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
