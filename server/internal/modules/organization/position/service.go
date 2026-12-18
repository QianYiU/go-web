// Package position implements position management. Its ordinary operation
// logs are written by HTTP middleware, as in the reference controller.
package position

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"

	"go-web/server/internal/db"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/adminform"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/shared/security"
)

type Service struct {
	store *store.Store
	ids   auditwrite.IDSource
}

func New(s *store.Store, _ *security.Policy, ids auditwrite.IDSource) *Service {
	return &Service{store: s, ids: ids}
}

func response(row db.Position) adminform.Record {
	return adminform.NewRecord(row.ID, row.Name, row.Code, row.Order, row.Status, row.Desc, row.CreatedAt, row.UpdatedAt)
}

func positionError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "positions_code_unique" {
		return &httpx.APIError{Code: 409, Message: "Position code already exists"}
	}
	return adminform.Missing(err, "Position")
}

func (s *Service) List(ctx context.Context, _ security.Actor) ([]adminform.Record, error) {
	rows, err := s.store.Queries().PositionList(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]adminform.Record, len(rows))
	for i, row := range rows {
		out[i] = response(row)
	}
	return out, nil
}

func (s *Service) Get(ctx context.Context, _ security.Actor, id int64) (adminform.Record, error) {
	row, err := s.store.Queries().PositionByID(ctx, id)
	if err != nil {
		return adminform.Record{}, positionError(err)
	}
	return response(row), nil
}

func (s *Service) Create(ctx context.Context, _ security.Actor, body adminform.Object) (adminform.Record, error) {
	f, err := body.Fields(true, 50)
	if err != nil {
		return adminform.Record{}, err
	}
	id, err := s.ids.NextID()
	if err != nil {
		return adminform.Record{}, err
	}
	row, err := s.store.Queries().PositionCreate(ctx, db.PositionCreateParams{ID: id, Name: f.Name.String, Code: f.Code.String, Order: f.Order, Status: f.Status.Int32, Desc: f.Desc})
	if err != nil {
		return adminform.Record{}, positionError(err)
	}
	return response(row), nil
}

func (s *Service) Update(ctx context.Context, _ security.Actor, id int64, body adminform.Object) (adminform.Record, error) {
	f, err := body.Fields(false, 50)
	if err != nil {
		return adminform.Record{}, err
	}
	row, err := s.store.Queries().PositionUpdate(ctx, db.PositionUpdateParams{ID: id, Name: f.Name, Code: f.Code, SortOrder: f.Order, Status: f.Status, Description: f.Desc})
	if err != nil {
		return adminform.Record{}, positionError(err)
	}
	return response(row), nil
}

func (s *Service) Delete(ctx context.Context, _ security.Actor, id int64) error {
	_, err := s.store.Queries().PositionDelete(ctx, id)
	return positionError(err)
}
