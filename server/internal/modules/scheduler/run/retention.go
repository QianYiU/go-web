package run

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/modules/scheduler/core"
	"go-web/server/internal/shared/adminform"
	"go-web/server/internal/shared/httpx"
)

const (
	cleanupBatch   = 500
	cleanupBudget  = 20 * time.Second
	cleanupTimeout = 5 * time.Second
)

func missing(err error) error { return adminform.Missing(err, "Scheduled task run") }

func (s *Service) Delete(ctx context.Context, id int64) error {
	return s.store.WithTx(ctx, func(q *db.Queries) error {
		record, err := q.SchedulerRunLock(ctx, id)
		if err != nil {
			return missing(err)
		}
		if !terminal(record.Status) {
			return missing(pgx.ErrNoRows)
		}
		if record.TriggerType == string(core.Manual) {
			return &httpx.APIError{Code: http.StatusConflict, Message: "Manual task runs are retained to preserve idempotent responses"}
		}
		// Deletion starts a fresh protection period, even for old tombstones.
		return q.SchedulerRunDelete(ctx, id)
	})
}

func tombstone(ctx context.Context, q *db.Queries, record db.ScheduledTaskRun) error {
	completed := record.FinishedAt
	if !completed.Valid {
		completed = record.CreatedAt
	}
	return q.SchedulerRunTombstone(ctx, db.SchedulerRunTombstoneParams{
		ExecutionKey: record.ExecutionKey, RunID: record.ID, TaskID: record.TaskID,
		TerminalStatus: record.Status, CompletedAt: completed,
	})
}

func (s *Service) Clean(ctx context.Context) (int64, error) {
	return s.clean(ctx, pgtype.Int4{}, cleanupBudget)
}

// DeleteOlderThan lets the cleanup handler spend only its remaining budget.
func (s *Service) DeleteOlderThan(ctx context.Context, days int32, budget time.Duration) (int64, error) {
	if days < 1 || days > 3650 {
		return 0, errors.New("execution retention must be between 1 and 3650 days")
	}
	return s.clean(ctx, pgtype.Int4{Int32: days, Valid: true}, budget)
}

func (s *Service) clean(ctx context.Context, days pgtype.Int4, budget time.Duration) (int64, error) {
	deadline := time.Now().Add(budget)
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return total, nil
		}
		batchCtx, cancel := context.WithTimeout(ctx, min(cleanupTimeout, remaining))
		count, err := s.store.Queries().SchedulerRunCleanBatch(batchCtx, db.SchedulerRunCleanBatchParams{
			RetentionDays: days, BatchSize: cleanupBatch,
		})
		batchErr := batchCtx.Err()
		cancel()
		if err != nil {
			if parentErr := ctx.Err(); parentErr != nil {
				return total, parentErr
			}
			var dbError *pgconn.PgError
			if errors.Is(batchErr, context.DeadlineExceeded) || (errors.As(err, &dbError) && dbError.Code == "57014") {
				return total, nil
			}
			return total, err
		}
		total += count
		if count < cleanupBatch {
			return total, nil
		}
	}
}

func truncateUTF8(value string, limit int) string {
	value = strings.ReplaceAll(strings.ToValidUTF8(value, "\uFFFD"), "\x00", "")
	if len(value) <= limit {
		return value
	}
	for !utf8.RuneStart(value[limit]) {
		limit--
	}
	return value[:limit]
}

func limitedOutput(output []byte) []byte {
	if len(output) == 0 {
		return nil
	}
	var compact bytes.Buffer
	if !utf8.Valid(output) || json.Compact(&compact, output) != nil {
		return []byte(`{"truncated":true,"serializationFailed":true}`)
	}
	if compact.Len() <= core.MaxOutputBytes {
		return compact.Bytes()
	}
	result, _ := json.Marshal(struct {
		Truncated     bool   `json:"truncated"`
		OriginalBytes int    `json:"originalBytes"`
		Preview       string `json:"preview"`
	}{true, compact.Len(), truncateUTF8(compact.String(), (core.MaxOutputBytes-128)/6)})
	return result
}
