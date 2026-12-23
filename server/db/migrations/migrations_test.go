package migrations_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"go-web/server/db/migrations"
	"go-web/server/internal/db"
	"go-web/server/internal/platform/store"
)

// This test needs an explicit, disposable database. It owns only its random schema.
func TestBaselineOnIsolatedSchema(t *testing.T) {
	url := os.Getenv("GO_WEB_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("GO_WEB_TEST_DATABASE_URL is not set")
	}
	config, err := pgx.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(config.Database), "test") {
		t.Fatal("database name must contain test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := pgx.ConnectConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(context.Background())
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	schema := "b1_" + hex.EncodeToString(random[:])
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, err := admin.Exec(cleanupCtx, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE"); err != nil {
			t.Errorf("drop isolated schema: %v", err)
		}
	}()
	config.RuntimeParams["search_path"] = schema
	sqlDB := stdlib.OpenDB(*config)
	defer sqlDB.Close()
	sqlDB.SetMaxOpenConns(3)
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	results, err := provider.Up(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 {
		t.Fatalf("first upgrade applied %d migrations, want 2", len(results))
	}
	results, err = provider.Up(ctx)
	if err != nil || len(results) != 0 {
		t.Fatalf("repeat upgrade applied %d migrations: %v", len(results), err)
	}
	var tables int
	if err := sqlDB.QueryRowContext(ctx, "SELECT count(*) FROM pg_tables WHERE schemaname = current_schema() AND tablename <> 'goose_db_version'").Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != 25 {
		t.Fatalf("got %d business tables, want 25", tables)
	}

	// Exercise an actual failing Goose migration without shipping a broken file.
	baseline, err := migrations.FS.ReadFile("00001_baseline.sql")
	if err != nil {
		t.Fatal(err)
	}
	tombstoneRetention, err := migrations.FS.ReadFile("00002_tombstone_retention.sql")
	if err != nil {
		t.Fatal(err)
	}
	broken, err := goose.NewProvider(goose.DialectPostgres, sqlDB, fstest.MapFS{
		"00001_baseline.sql":            {Data: baseline},
		"00002_tombstone_retention.sql": {Data: tombstoneRetention},
		"00003_failure.sql":             {Data: []byte("-- +goose Up\nCREATE TABLE rollback_probe (id bigint);\nSELECT 1 / 0;\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = broken.Up(ctx)
	requireSQLState(t, err, "22012")
	var rolledBack bool
	if err := sqlDB.QueryRowContext(ctx, "SELECT to_regclass('rollback_probe') IS NULL AND max(version_id) = 2 FROM goose_db_version").Scan(&rolledBack); err != nil || !rolledBack {
		t.Fatalf("failed migration changed schema or version: rollback=%v err=%v", rolledBack, err)
	}

	poolConfig, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	poolConfig.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	s := store.New(pool)
	insertUser := `INSERT INTO users (id,email,username,password_hash) VALUES ($1,$2,$3,'hash')`
	if err := s.WithTxScope(ctx, pgx.TxOptions{}, func(_ *db.Queries, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, insertUser, 1, "First@Example.com", "first")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// Canonical email uniqueness must reject a distinct raw email spelling.
	_, err = pool.Exec(ctx, insertUser, 2, " first@example.com ", "second")
	requireSQLState(t, err, "23505")
	_, err = pool.Exec(ctx, `INSERT INTO departments (id,parent_id,name,code) VALUES (10,999,'orphan','orphan')`)
	requireSQLState(t, err, "23503")
	_, err = pool.Exec(ctx, `INSERT INTO operation_logs (id,module,action,method,url,status,category) VALUES (10,'test','test','GET','/',1,'invalid')`)
	requireSQLState(t, err, "23514")

	// A session may have multiple old tokens but only one current token.
	const session = "8e5c8448-c80b-4834-8023-150d85a274bf"
	if _, err := pool.Exec(ctx, `INSERT INTO auth_sessions (id,user_id,expires_at,expiration_mode)
		VALUES ($1,1,now()+interval '1 day','sliding')`, session); err != nil {
		t.Fatal(err)
	}
	const tokenSQL = `INSERT INTO refresh_tokens (id,user_id,session_id,token_hash,expiration_mode,expires_at)
		VALUES ($1,1,$2,$3,'sliding',now()+interval '1 day')`
	if _, err := pool.Exec(ctx, tokenSQL, 1, session, "hash-one"); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, tokenSQL, 2, session, "hash-two")
	requireSQLState(t, err, "23505")
	if _, err := pool.Exec(ctx, "UPDATE refresh_tokens SET used_at=now() WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, tokenSQL, 2, session, "hash-two"); err != nil {
		t.Fatalf("used token should allow replacement: %v", err)
	}
	// An error from a transaction callback must leave no writes behind.
	rollback := errors.New("rollback")
	err = s.WithTxScope(ctx, pgx.TxOptions{}, func(_ *db.Queries, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, insertUser, 3, "third@example.com", "third"); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatalf("transaction returned %v", err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM users WHERE id=3").Scan(&count); err != nil || count != 0 {
		t.Fatalf("rollback count=%d err=%v", count, err)
	}
	firstEntered := make(chan struct{})
	releaseFirst := make(chan struct{})
	firstDone := make(chan error, 1)
	go func() {
		firstDone <- s.WithSessionLock(ctx, 87124366, func(lockCtx context.Context) error {
			close(firstEntered)
			select {
			case <-releaseFirst:
				return nil
			case <-lockCtx.Done():
				return lockCtx.Err()
			}
		})
	}()
	select {
	case <-firstEntered:
	case err := <-firstDone:
		t.Fatalf("first lock did not enter callback: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	secondCtx, secondCancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer secondCancel()
	called := false
	err = s.WithSessionLock(secondCtx, 87124366, func(context.Context) error {
		called = true
		return nil
	})
	if !errors.Is(err, context.DeadlineExceeded) || called {
		t.Fatalf("second lock error=%v callback-called=%t", err, called)
	}
	close(releaseFirst)
	if err := <-firstDone; err != nil {
		t.Fatal(err)
	}
	if err := s.WithSessionLock(ctx, 87124366, func(context.Context) error { return nil }); err != nil {
		t.Fatalf("lock was not released: %v", err)
	}
	canceled, stop := context.WithCancel(ctx)
	defer stop()
	err = s.WithSessionLock(canceled, 87124366, func(context.Context) error {
		stop()
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled lock was reported as successful: %v", err)
	}
}

func requireSQLState(t *testing.T, err error, want string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != want {
		t.Fatalf("want SQLSTATE %s, got %v", want, err)
	}
}
