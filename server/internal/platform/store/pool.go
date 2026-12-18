package store

import (
	"context"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5/pgxpool"

	"go-web/server/internal/platform/config"
)

// OpenPool preserves pgx's PG* and DATABASE_URL support across all processes.
// A connection is established lazily on the first query.
func OpenPool(ctx context.Context, cfg config.Database) (*pgxpool.Pool, error) {
	pg, err := pgxpool.ParseConfig(cfg.URL)
	if err != nil {
		return nil, errors.New("invalid PostgreSQL configuration, check DATABASE_URL and PG* variables")
	}
	pg.MaxConns = int32(cfg.PoolMax)
	pg.ConnConfig.RuntimeParams["statement_timeout"] = strconv.FormatInt(cfg.StatementTimeout.Milliseconds(), 10)
	pg.ConnConfig.RuntimeParams["timezone"] = "UTC"
	pool, err := pgxpool.NewWithConfig(ctx, pg)
	if err != nil {
		return nil, errors.New("cannot initialize PostgreSQL pool")
	}
	return pool, nil
}
