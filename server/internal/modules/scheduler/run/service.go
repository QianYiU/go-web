package run

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/httpx"
)

type Service struct{ store *store.Store }

func New(s *store.Store) *Service { return &Service{store: s} }

type Query struct {
	httpx.PageRequest
	TaskID          pgtype.Int8
	Keyword, Status string
	TriggerType     string
	StartedFrom     pgtype.Timestamptz
	StartedTo       pgtype.Timestamptz
}

func (s *Service) List(ctx context.Context, filter Query) (httpx.Page[Response], error) {
	var total int64
	list := []Response{}
	err := s.store.WithTxOptions(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(q *db.Queries) error {
		var err error
		total, err = q.SchedulerRunCount(ctx, db.SchedulerRunCountParams{
			TaskID: filter.TaskID, Keyword: filter.Keyword, Status: filter.Status,
			TriggerType: filter.TriggerType, StartedFrom: filter.StartedFrom, StartedTo: filter.StartedTo,
		})
		if err != nil || filter.Offset() >= total {
			return err
		}
		rows, err := q.SchedulerRunPage(ctx, db.SchedulerRunPageParams{
			TaskID: filter.TaskID, Keyword: filter.Keyword, Status: filter.Status,
			TriggerType: filter.TriggerType, StartedFrom: filter.StartedFrom, StartedTo: filter.StartedTo,
			PageSize: filter.Limit(), PageOffset: filter.Offset(),
		})
		for _, row := range rows {
			list = append(list, ToResponse(row))
		}
		return err
	})
	return httpx.NewPage(filter.PageRequest, total, list), err
}

func (s *Service) Find(ctx context.Context, id int64) (Response, error) {
	record, err := s.store.Queries().SchedulerRunFind(ctx, id)
	return ToResponse(record), missing(err)
}

func terminal(status string) bool {
	return status == "SUCCESS" || status == "FAILED" || status == "SKIPPED"
}

func timestamp(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: true}
}
