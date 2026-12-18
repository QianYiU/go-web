package snowflake

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/platform/store"
)

type postgresRegistry struct {
	store *store.Store
	owner db.SnowflakeReleaseParams
	host  string
}

func newRegistry(cfg Config, s *store.Store) (*postgresRegistry, error) {
	host, err := os.Hostname()
	if err != nil {
		return nil, ErrInitialization
	}
	token, err := uuid.NewRandom()
	if err != nil {
		return nil, ErrInitialization
	}
	return &postgresRegistry{
		store: s, host: host,
		owner: db.SnowflakeReleaseParams{DatacenterID: int32(cfg.DatacenterID), WorkerID: int32(cfg.WorkerID), OwnerToken: pgtype.UUID{Bytes: token, Valid: true}},
	}, nil
}

// Each operation gets its own transaction, including when a business caller
// has an open transaction. A RETURNING row alone cannot authorize issuance.
func (r *postgresRegistry) durable(ctx context.Context, fn func(context.Context, *db.Queries) error) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return r.store.WithTxScope(ctx, pgx.TxOptions{}, func(q *db.Queries, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('synchronous_commit','on',true),
			set_config('lock_timeout','1s',true), set_config('statement_timeout','5s',true)`); err != nil {
			return err
		}
		return fn(ctx, q)
	})
}

func (r *postgresRegistry) claim(ctx context.Context) (int64, error) {
	floor := epoch - 1
	err := r.durable(ctx, func(ctx context.Context, q *db.Queries) error {
		h, err := q.SnowflakeClaim(ctx, db.SnowflakeClaimParams{
			DatacenterID: r.owner.DatacenterID, WorkerID: r.owner.WorkerID, OwnerToken: r.owner.OwnerToken,
			OwnerHost: r.host, OwnerPid: int32(os.Getpid()),
		})
		if h.Valid {
			floor = h.Int64
		}
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNodeOccupied
	}
	if err != nil {
		return 0, ErrInitialization
	}
	return floor, nil
}

func (r *postgresRegistry) reserve(ctx context.Context, target int64) (int64, error) {
	var h pgtype.Int8
	err := r.durable(ctx, func(ctx context.Context, q *db.Queries) error {
		var err error
		h, err = q.SnowflakeReserve(ctx, db.SnowflakeReserveParams{
			DatacenterID: r.owner.DatacenterID, WorkerID: r.owner.WorkerID, OwnerToken: r.owner.OwnerToken, Target: target,
		})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrOwnershipLost
	}
	if err != nil || !h.Valid {
		return 0, ErrReservationFailed
	}
	return h.Int64, nil
}

func (r *postgresRegistry) release(ctx context.Context) error {
	return r.releaseOwner(ctx, true)
}

func (r *postgresRegistry) releaseOwner(ctx context.Context, allowRetry bool) error {
	err := r.durable(ctx, func(ctx context.Context, q *db.Queries) error {
		n, err := q.SnowflakeRelease(ctx, r.owner)
		if err != nil || n == 1 {
			return err
		}
		// Only Close can accept an already released row after a lost reply.
		// Manual recovery must always match a currently occupied row.
		if allowRetry {
			free, err := q.SnowflakeReleased(ctx, db.SnowflakeReleasedParams{DatacenterID: r.owner.DatacenterID, WorkerID: r.owner.WorkerID})
			if err != nil {
				return err
			}
			if free.Valid && free.Bool {
				return nil
			}
		}
		return ErrOwnershipLost
	})
	if errors.Is(err, ErrOwnershipLost) || errors.Is(err, pgx.ErrNoRows) {
		return ErrOwnershipLost
	}
	if err != nil {
		return ErrReleaseFailed
	}
	return nil
}

// Recover releases a single database-mode owner after an operator has
// confirmed that its process has stopped. It never changes the watermark.
func Recover(ctx context.Context, s *store.Store, cfg Config, token uuid.UUID, confirmed bool) error {
	if !confirmed {
		return ErrUnconfirmed
	}
	if !cfg.valid() {
		return ErrInvalidIdentity
	}
	if token == uuid.Nil {
		return ErrOwnershipLost
	}
	r := postgresRegistry{store: s, owner: db.SnowflakeReleaseParams{
		DatacenterID: int32(cfg.DatacenterID), WorkerID: int32(cfg.WorkerID), OwnerToken: pgtype.UUID{Bytes: token, Valid: true},
	}}
	return r.releaseOwner(ctx, false)
}
