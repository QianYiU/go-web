// Package audit owns log queries and retention. Audit creation lives in auditwrite.
package audit

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/security"
)

const (
	MinRetentionDays = 180
	day              = 24 * time.Hour
	maxPage          = 9_007_199_254_740_991
)

type Service struct {
	store  *store.Store
	policy *security.Policy
	writer *auditwrite.Writer
	now    func() time.Time
}

func New(s *store.Store, policy *security.Policy, ids auditwrite.IDSource) *Service {
	return &Service{store: s, policy: policy, writer: auditwrite.New(s, ids), now: time.Now}
}

func (s *Service) ListLogin(ctx context.Context, actor security.Actor, query PageQuery) (Page[LoginResponse], error) {
	var rows []db.LoginLog
	var total int64
	err := s.readPage(ctx, query, func(q *db.Queries, offset int64) error {
		var err error
		total, err = q.AuditLoginLogCount(ctx, query.Keyword)
		if err != nil {
			return err
		}
		rows, err = q.AuditLoginLogList(ctx, db.AuditLoginLogListParams{Keyword: query.Keyword, PageOffset: offset, PageSize: query.PageSize})
		return err
	})
	if err != nil {
		return Page[LoginResponse]{}, err
	}
	cutoff := s.cutoff(MinRetentionDays)
	list := make([]LoginResponse, 0, len(rows))
	for _, row := range rows {
		list = append(list, loginResponse(row, allowedActions(LoginLog, actor, row.CreatedAt, "", cutoff)))
	}
	return makePage(query, total, list), nil
}

func (s *Service) ListOperation(ctx context.Context, actor security.Actor, query PageQuery) (Page[OperationResponse], error) {
	var rows []db.OperationLog
	var total int64
	err := s.readPage(ctx, query, func(q *db.Queries, offset int64) error {
		var err error
		total, err = q.AuditOperationLogCount(ctx, query.Keyword)
		if err != nil {
			return err
		}
		rows, err = q.AuditOperationLogList(ctx, db.AuditOperationLogListParams{Keyword: query.Keyword, PageOffset: offset, PageSize: query.PageSize})
		return err
	})
	if err != nil {
		return Page[OperationResponse]{}, err
	}
	cutoff := s.cutoff(MinRetentionDays)
	list := make([]OperationResponse, 0, len(rows))
	for _, row := range rows {
		list = append(list, operationResponse(row, allowedActions(OperationLog, actor, row.CreatedAt, row.Category, cutoff)))
	}
	return makePage(query, total, list), nil
}

func (s *Service) readPage(ctx context.Context, query PageQuery, read func(*db.Queries, int64) error) error {
	if err := query.validate(); err != nil {
		return err
	}
	return s.store.WithTxOptions(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(q *db.Queries) error {
		return read(q, (query.Page-1)*int64(query.PageSize))
	})
}

func makePage[T any](query PageQuery, total int64, rows []T) Page[T] {
	size := int64(query.PageSize)
	pages := total / size
	if total%size != 0 {
		pages++
	}
	return Page[T]{List: rows, Total: total, Page: query.Page, PageSize: query.PageSize, TotalPages: pages}
}

func allowedActions(kind Kind, actor security.Actor, createdAt pgtype.Timestamp, category string, cutoff pgtype.Timestamp) []string {
	if createdAt.Valid && createdAt.Time.Before(cutoff.Time) && (kind == LoginLog || category == "operation") && slices.Contains(actor.Permissions, kind.deletePermission()) {
		return []string{"delete"}
	}
	return []string{}
}

func (s *Service) cutoff(retentionDays int) pgtype.Timestamp {
	// The shared contract and PostgreSQL compare the same millisecond cutoff.
	value := s.now().UTC().Truncate(time.Millisecond).Add(-time.Duration(retentionDays) * day)
	return pgtype.Timestamp{Time: value, Valid: true}
}
