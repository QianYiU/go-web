package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/joho/godotenv"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	"go-web/server/db/migrations"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "migrate:", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) != 2 || (os.Args[1] != "status" && os.Args[1] != "up") {
		return errors.New("usage: go run ./cmd/migrate status|up")
	}
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("cannot load .env; check file permissions and syntax")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	config, err := pgx.ParseConfig(os.Getenv("DATABASE_URL"))
	if err != nil {
		return errors.New("invalid PostgreSQL configuration; check DATABASE_URL and PG* variables")
	}
	conn := stdlib.OpenDB(*config)
	defer conn.Close()
	conn.SetMaxOpenConns(3)
	conn.SetConnMaxLifetime(10 * time.Minute)
	if err := conn.PingContext(ctx); err != nil {
		return fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	var dbName string
	if err := conn.QueryRowContext(ctx, "SELECT current_database()").Scan(&dbName); err != nil {
		return err
	}
	if os.Args[1] == "status" {
		return status(ctx, conn, dbName)
	}
	if err := safeTarget(ctx, conn, dbName); err != nil {
		return err
	}
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return err
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, conn, migrations.FS, goose.WithSessionLocker(locker))
	if err != nil {
		return fmt.Errorf("load migrations: %w", err)
	}
	results, err := provider.Up(ctx)
	if err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}
	fmt.Printf("database=%s applied=%d\n", dbName, len(results))
	return nil
}

// status deliberately avoids goose.Status: that method creates its version table.
func status(ctx context.Context, conn *sql.DB, dbName string) error {
	versions, err := migrationVersions()
	if err != nil {
		return err
	}
	var exists bool
	if err := conn.QueryRowContext(ctx, "SELECT to_regclass(current_schema() || '.goose_db_version') IS NOT NULL").Scan(&exists); err != nil {
		return err
	}
	if !exists {
		fmt.Printf("database=%s version=0 pending=%d\n", dbName, len(versions))
		return nil
	}
	var version int64
	if err := conn.QueryRowContext(ctx, "SELECT coalesce(max(version_id), 0) FROM goose_db_version WHERE is_applied").Scan(&version); err != nil {
		return err
	}
	pending := 0
	for _, candidate := range versions {
		if candidate > version {
			pending++
		}
	}
	fmt.Printf("database=%s version=%d pending=%d\n", dbName, version, pending)
	return nil
}

func migrationVersions() ([]int64, error) {
	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		return nil, err
	}
	versions := make([]int64, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".sql") {
			continue
		}
		prefix, _, found := strings.Cut(name, "_")
		if !found {
			return nil, fmt.Errorf("invalid migration filename %q", name)
		}
		version, err := strconv.ParseInt(prefix, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid migration filename %q: %w", name, err)
		}
		versions = append(versions, version)
	}
	return versions, nil
}

func safeTarget(ctx context.Context, conn *sql.DB, dbName string) error {
	expected := strings.TrimSpace(os.Getenv("GO_WEB_MIGRATION_DATABASE"))
	if expected == "" || expected != dbName || dbName == "postgres" || strings.HasPrefix(dbName, "template") {
		return errors.New("up requires GO_WEB_MIGRATION_DATABASE matching an independent target database")
	}
	var applied bool
	if err := conn.QueryRowContext(ctx, "SELECT to_regclass(current_schema() || '.goose_db_version') IS NOT NULL").Scan(&applied); err != nil {
		return err
	}
	if !applied {
		var count int
		if err := conn.QueryRowContext(ctx, "SELECT count(*) FROM pg_catalog.pg_tables WHERE schemaname = current_schema()").Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			return errors.New("target schema is not empty; refusing to initialize an existing database")
		}
	}
	return nil
}
