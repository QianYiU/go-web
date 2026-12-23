package handlers

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"go-web/server/internal/db"
)

const sessionCleanupStatementTimeout = time.Second

type sessionPreview struct {
	DryRun            bool  `json:"dryRun"`
	RetentionDays     int32 `json:"retentionDays"`
	CandidateSessions int64 `json:"candidateSessions"`
	CandidateTokens   int64 `json:"candidateTokens"`
	EstimatedBatches  int64 `json:"estimatedBatches"`
	ElapsedMs         int64 `json:"elapsedMs"`
}

type sessionCleanupResult struct {
	DryRun          bool   `json:"dryRun"`
	RetentionDays   int32  `json:"retentionDays"`
	DeletedTokens   int64  `json:"deletedTokens"`
	DeletedSessions int64  `json:"deletedSessions"`
	Batches         int    `json:"batches"`
	StopReason      string `json:"stopReason"`
	ElapsedMs       int64  `json:"elapsedMs"`
}

func (s *Service) cleanupSessions(ctx context.Context, opts parameters) (any, error) {
	started := time.Now()
	if opts.DryRun {
		count, err := s.store.Queries().SchedulerSessionRetentionPreview(ctx, opts.RetentionDays)
		if err != nil {
			return nil, err
		}
		return sessionPreview{
			DryRun: true, RetentionDays: opts.RetentionDays, CandidateTokens: count.Tokens,
			CandidateSessions: count.Sessions, EstimatedBatches: max(
				(count.Tokens+int64(opts.TokenBatchSize)-1)/int64(opts.TokenBatchSize),
				(count.Sessions+int64(opts.SessionBatchSize)-1)/int64(opts.SessionBatchSize),
			), ElapsedMs: time.Since(started).Round(time.Millisecond).Milliseconds(),
		}, nil
	}

	result := sessionCleanupResult{RetentionDays: opts.RetentionDays, StopReason: "max-batches"}
	for result.Batches < opts.MaxBatches {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		result.Batches++
		tokens, sessions, err := s.cleanupSessionBatch(ctx, opts)
		result.DeletedTokens += tokens
		result.DeletedSessions += sessions
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != "57014" {
				return nil, err
			}
			result.StopReason = "budget"
			break
		}
		if tokens == 0 && sessions == 0 {
			result.StopReason = "idle"
			break
		}
	}
	result.ElapsedMs = time.Since(started).Round(time.Millisecond).Milliseconds()
	return result, nil
}

// Each step commits independently so a parent delete can only remove a
// session whose children were already removed in bounded token batches.
func (s *Service) cleanupSessionBatch(ctx context.Context, opts parameters) (int64, int64, error) {
	tokens, err := s.sessionCleanupStep(ctx, func(queryCtx context.Context, q *db.Queries) (int64, error) {
		return q.SchedulerSessionRetentionDeleteTokens(queryCtx, db.SchedulerSessionRetentionDeleteTokensParams{
			RetentionDays: opts.RetentionDays, BatchSize: opts.TokenBatchSize,
		})
	})
	if err != nil {
		return 0, 0, err
	}
	sessions, err := s.sessionCleanupStep(ctx, func(queryCtx context.Context, q *db.Queries) (int64, error) {
		return q.SchedulerSessionRetentionDeleteSessions(queryCtx, db.SchedulerSessionRetentionDeleteSessionsParams{
			RetentionDays: opts.RetentionDays, BatchSize: opts.SessionBatchSize,
		})
	})
	return tokens, sessions, err
}

func (s *Service) sessionCleanupStep(ctx context.Context, query func(context.Context, *db.Queries) (int64, error)) (int64, error) {
	var count int64
	err := s.store.WithTxScope(ctx, pgx.TxOptions{}, func(q *db.Queries, tx pgx.Tx) error {
		deadline, _ := ctx.Deadline()
		budget := min(sessionCleanupStatementTimeout, time.Until(deadline))
		ms := max(1, budget.Milliseconds())
		if _, err := tx.Exec(ctx, `SELECT set_config('statement_timeout', $1, true)`, strconv.FormatInt(ms, 10)); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		// Let PostgreSQL finish or time out this short statement so cancellation
		// can roll it back before returning the connection. The extended
		// deadline bounds the client even if the connection stops responding.
		queryCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), budget+time.Second)
		defer cancel()
		var err error
		count, err = query(queryCtx, q)
		if err != nil {
			return err
		}
		return ctx.Err()
	})
	if err != nil {
		return 0, err
	}
	return count, nil
}
