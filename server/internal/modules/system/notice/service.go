// Package notice manages system announcements.
package notice

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/adminform"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/httpx"
)

type Service struct {
	store *store.Store
	ids   auditwrite.IDSource
}

func New(s *store.Store, ids auditwrite.IDSource) *Service {
	return &Service{store: s, ids: ids}
}

func (s *Service) list(ctx context.Context, query httpx.PageRequest, keyword string) (httpx.Page[Response], error) {
	var rows []db.Notice
	var total int64
	err := s.store.WithTxOptions(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(q *db.Queries) error {
		var err error
		total, err = q.NoticeCount(ctx, keyword)
		if err != nil {
			return err
		}
		rows, err = q.NoticeList(ctx, db.NoticeListParams{
			Keyword: keyword, PageSize: query.Limit(), PageOffset: query.Offset(),
		})
		return err
	})
	if err != nil {
		return httpx.Page[Response]{}, err
	}
	list := make([]Response, len(rows))
	for i, row := range rows {
		list[i] = response(row)
	}
	return httpx.NewPage(query, total, list), nil
}

func (s *Service) get(ctx context.Context, id int64) (Response, error) {
	row, err := s.store.Queries().NoticeByID(ctx, id)
	return response(row), adminform.Missing(err, "Notice")
}

func (s *Service) create(ctx context.Context, userID int64, body adminform.Object) (Response, error) {
	params, err := parse(body, true)
	if err != nil {
		return Response{}, err
	}
	id, err := s.ids.NextID()
	if err != nil {
		return Response{}, err
	}
	row, err := s.store.Queries().NoticeCreate(ctx, db.NoticeCreateParams{
		ID: id, Title: params.Title.String, Content: params.Content.String,
		Type: params.Type.Int32, Status: params.Status.Int32, CreatedBy: pgtype.Int8{Int64: userID, Valid: true},
	})
	return response(row), err
}

func (s *Service) update(ctx context.Context, id int64, body adminform.Object) (Response, error) {
	params, err := parse(body, false)
	if err != nil {
		return Response{}, err
	}
	params.ID = id
	row, err := s.store.Queries().NoticeUpdate(ctx, params)
	return response(row), adminform.Missing(err, "Notice")
}

func (s *Service) delete(ctx context.Context, id int64) error {
	_, err := s.store.Queries().NoticeDelete(ctx, id)
	return adminform.Missing(err, "Notice")
}
