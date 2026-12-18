package audit

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/shared/security"
)

const (
	maxRetentionDays = 3650
	maxBatchSize     = 500
	maxCleanBatches  = 100
	batchTimeout     = time.Second
	httpCleanTimeout = 30 * time.Second
)

var noLogMutations = errors.New("cleanup batch found no unlocked eligible logs")

type CleanupOptions struct {
	RetentionDays int
	BatchSize     int32
	MaxBatches    int
	Execute       bool // The default previews eligible rows.
}

type ScheduledCleanup struct {
	TaskID, RunID, InitiatorID int64
	Manual                     bool
}

type CleanupSummary struct {
	DryRun        bool              `json:"dryRun"`
	RetentionDays int               `json:"retentionDays"`
	Cutoff        string            `json:"cutoff"`
	Operation     KindCleanupResult `json:"operation"`
	Login         KindCleanupResult `json:"login"`
}

type KindCleanupResult struct {
	DeletedCount   int64  `json:"deletedCount"`
	CandidateCount *int64 `json:"candidateCount,omitempty"`
	HasMore        bool   `json:"hasMore"`
	Batches        int    `json:"batches"`
	RetentionDays  int    `json:"retentionDays"`
	Cutoff         string `json:"cutoff"`
}

func (s *Service) Delete(ctx context.Context, actor security.Actor, kind Kind, id int64) error {
	if !kind.valid() {
		return validation("kind", "Invalid log kind")
	}
	cutoff := s.cutoff(MinRetentionDays)
	return s.policy.Run(ctx, actor, kind.deletePermission(), security.Targets{}, func(tx pgx.Tx, _ security.PolicyActor) (auditwrite.Event, error) {
		q := db.New(tx)
		eligible, err := canDelete(ctx, q, kind, id, cutoff)
		if errors.Is(err, pgx.ErrNoRows) {
			return auditwrite.Event{}, &httpx.APIError{Code: http.StatusNotFound, Message: "Log not found"}
		}
		if err != nil {
			return auditwrite.Event{}, err
		}
		if !eligible {
			return auditwrite.Event{}, &httpx.APIError{Code: http.StatusForbidden, Message: "Security audit and logs retained for 180 days cannot be deleted"}
		}
		n, err := deleteLog(ctx, q, kind, id, cutoff)
		if err != nil {
			return auditwrite.Event{}, err
		}
		if n != 1 {
			return auditwrite.Event{}, errors.New("locked log could not be deleted")
		}
		return auditwrite.Event{Module: string(kind), Action: "delete", TargetID: strconv.FormatInt(id, 10),
			Detail: map[string]any{"deletedCount": n, "cutoff": httpx.ISO(cutoff.Time)}}, nil
	})
}

func (s *Service) Clean(ctx context.Context, actor security.Actor, kind Kind) (CleanResponse, error) {
	if !kind.valid() {
		return CleanResponse{}, validation("kind", "Invalid log kind")
	}
	budget, cancel := context.WithTimeout(ctx, httpCleanTimeout)
	defer cancel()
	opts := CleanupOptions{RetentionDays: MinRetentionDays, BatchSize: maxBatchSize, MaxBatches: maxCleanBatches, Execute: true}
	cutoff := s.cutoff(opts.RetentionDays)
	result, err := runKind(ctx, budget, opts, cutoff, func(batchCtx context.Context) (KindCleanupResult, error) {
		var batch KindCleanupResult
		err := s.policy.Run(batchCtx, actor, kind.deletePermission(), security.Targets{}, func(tx pgx.Tx, _ security.PolicyActor) (auditwrite.Event, error) {
			var err error
			batch, err = cleanBatch(batchCtx, db.New(tx), kind, opts, cutoff)
			if err != nil {
				return auditwrite.Event{}, err
			}
			if batch.DeletedCount == 0 {
				return auditwrite.Event{}, noLogMutations
			}
			return cleanupEvent(kind, opts, cutoff, batch.DeletedCount, ScheduledCleanup{}), nil
		})
		if errors.Is(err, noLogMutations) {
			err = batchCtx.Err()
		}
		return batch, err
	})
	if err != nil {
		return CleanResponse{}, err
	}
	return CleanResponse{
		Message: "Expired logs cleaned; security audit and retained logs are preserved", DeletedCount: result.DeletedCount,
		RetentionDays: result.RetentionDays, Cutoff: result.Cutoff, HasMore: result.HasMore,
	}, nil
}

// CleanScheduled shares the same retention predicates and batch limits as HTTP.
// A manual initiator must still hold all cleanup permissions in every batch.
func (s *Service) CleanScheduled(ctx context.Context, opts CleanupOptions, source ScheduledCleanup) (CleanupSummary, error) {
	if err := opts.normalize(); err != nil {
		return CleanupSummary{}, err
	}
	if source.TaskID <= 0 || source.RunID <= 0 || source.InitiatorID < 0 || (source.Manual && source.InitiatorID == 0) {
		return CleanupSummary{}, &httpx.APIError{Code: http.StatusForbidden, Message: "Cleanup requires a valid scheduled execution and manual initiator"}
	}
	cutoff := s.cutoff(opts.RetentionDays)
	summary := CleanupSummary{DryRun: !opts.Execute, RetentionDays: opts.RetentionDays, Cutoff: httpx.ISO(cutoff.Time)}
	var err error
	summary.Operation, err = s.cleanScheduledKind(ctx, OperationLog, opts, cutoff, source)
	if err == nil {
		summary.Login, err = s.cleanScheduledKind(ctx, LoginLog, opts, cutoff, source)
	}
	return summary, err
}

func (s *Service) cleanScheduledKind(ctx context.Context, kind Kind, opts CleanupOptions, cutoff pgtype.Timestamp, source ScheduledCleanup) (KindCleanupResult, error) {
	return runKind(ctx, ctx, opts, cutoff, func(batchCtx context.Context) (KindCleanupResult, error) {
		var batch KindCleanupResult
		err := s.store.WithTxScope(batchCtx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(q *db.Queries, tx pgx.Tx) error {
			var identity auditwrite.Identity
			var err error
			if source.InitiatorID != 0 {
				identity, err = security.RequireQueuedActor(batchCtx, tx, source.InitiatorID, OperationLog.deletePermission(), LoginLog.deletePermission())
				if err != nil {
					return err
				}
			}
			batch, err = cleanBatch(batchCtx, q, kind, opts, cutoff)
			if err != nil {
				return err
			}
			if batch.DeletedCount > 0 {
				if err := s.writer.Security(batchCtx, tx, identity, cleanupEvent(kind, opts, cutoff, batch.DeletedCount, source)); err != nil {
					return err
				}
			}
			return batchCtx.Err()
		})
		return batch, err
	})
}

func (o *CleanupOptions) normalize() error {
	if o.RetentionDays == 0 {
		o.RetentionDays = MinRetentionDays
	}
	if o.BatchSize == 0 {
		o.BatchSize = maxBatchSize
	}
	if o.MaxBatches == 0 {
		o.MaxBatches = maxCleanBatches
	}
	if o.RetentionDays < MinRetentionDays || o.RetentionDays > maxRetentionDays {
		return validation("retentionDays", "Must be between 180 and 3650")
	}
	if o.BatchSize < 1 || o.BatchSize > maxBatchSize {
		return validation("batchSize", "Must be between 1 and 500")
	}
	if o.MaxBatches < 1 || o.MaxBatches > maxCleanBatches {
		return validation("maxBatches", "Must be between 1 and 100")
	}
	return nil
}

func runKind(parent, budget context.Context, opts CleanupOptions, cutoff pgtype.Timestamp, runBatch func(context.Context) (KindCleanupResult, error)) (KindCleanupResult, error) {
	result := KindCleanupResult{HasMore: true, RetentionDays: opts.RetentionDays, Cutoff: httpx.ISO(cutoff.Time)}
	for result.Batches < opts.MaxBatches && budget.Err() == nil {
		batchCtx, cancel := context.WithTimeout(budget, batchTimeout)
		batch, err := runBatch(batchCtx)
		cancel()
		if err != nil {
			if parent.Err() != nil {
				return result, parent.Err()
			}
			if opts.Execute && isBatchTimeout(err) {
				break
			}
			return result, err
		}
		result.DeletedCount += batch.DeletedCount
		result.CandidateCount = batch.CandidateCount
		result.HasMore = batch.HasMore
		if !opts.Execute {
			return result, parent.Err()
		}
		result.Batches++
		if !result.HasMore || batch.DeletedCount == 0 {
			break
		}
	}
	return result, parent.Err()
}

func isBatchTimeout(err error) bool {
	var pgErr *pgconn.PgError
	return errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &pgErr) && pgErr.Code == "57014")
}

func cleanupEvent(kind Kind, opts CleanupOptions, cutoff pgtype.Timestamp, count int64, source ScheduledCleanup) auditwrite.Event {
	target := "retention"
	detail := map[string]any{"deletedCount": count, "retentionDays": opts.RetentionDays, "cutoff": httpx.ISO(cutoff.Time)}
	if source.TaskID != 0 {
		target = strconv.FormatInt(source.TaskID, 10)
		detail["taskId"] = target
		detail["runId"] = strconv.FormatInt(source.RunID, 10)
		if source.InitiatorID != 0 {
			detail["triggeredBy"] = strconv.FormatInt(source.InitiatorID, 10)
		}
	}
	return auditwrite.Event{Module: string(kind), Action: "clean", TargetID: target, Detail: detail}
}

func canDelete(ctx context.Context, q *db.Queries, kind Kind, id int64, cutoff pgtype.Timestamp) (bool, error) {
	if kind == LoginLog {
		return q.AuditLoginLogCanDelete(ctx, db.AuditLoginLogCanDeleteParams{ID: id, Cutoff: cutoff})
	}
	return q.AuditOperationLogCanDelete(ctx, db.AuditOperationLogCanDeleteParams{ID: id, Cutoff: cutoff})
}

func deleteLog(ctx context.Context, q *db.Queries, kind Kind, id int64, cutoff pgtype.Timestamp) (int64, error) {
	if kind == LoginLog {
		return q.AuditLoginLogDelete(ctx, db.AuditLoginLogDeleteParams{ID: id, Cutoff: cutoff})
	}
	return q.AuditOperationLogDelete(ctx, db.AuditOperationLogDeleteParams{ID: id, Cutoff: cutoff})
}

func cleanBatch(ctx context.Context, q *db.Queries, kind Kind, opts CleanupOptions, cutoff pgtype.Timestamp) (KindCleanupResult, error) {
	if !opts.Execute {
		if kind == LoginLog {
			n, err := q.AuditLoginLogExpiredCount(ctx, cutoff)
			return KindCleanupResult{CandidateCount: &n, HasMore: n > 0}, err
		}
		n, err := q.AuditOperationLogExpiredCount(ctx, cutoff)
		return KindCleanupResult{CandidateCount: &n, HasMore: n > 0}, err
	}
	if kind == LoginLog {
		n, err := q.AuditLoginLogCleanBatch(ctx, db.AuditLoginLogCleanBatchParams{Cutoff: cutoff, BatchSize: opts.BatchSize})
		if err != nil {
			return KindCleanupResult{}, err
		}
		more, err := q.AuditLoginLogExpired(ctx, cutoff)
		return KindCleanupResult{DeletedCount: n, HasMore: more}, err
	}
	n, err := q.AuditOperationLogCleanBatch(ctx, db.AuditOperationLogCleanBatchParams{Cutoff: cutoff, BatchSize: opts.BatchSize})
	if err != nil {
		return KindCleanupResult{}, err
	}
	more, err := q.AuditOperationLogExpired(ctx, cutoff)
	return KindCleanupResult{DeletedCount: n, HasMore: more}, err
}
