// Package dictionary owns the dictionary type and item catalog.
package dictionary

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/platform/store"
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

func (s *Service) Types(ctx context.Context) ([]db.DictType, error) {
	return s.store.Queries().DictionaryTypes(ctx)
}

func (s *Service) TypeByID(ctx context.Context, id int64) (db.DictType, error) {
	row, err := s.store.Queries().DictionaryTypeByID(ctx, id)
	return row, dictionaryError(err, "Dict type")
}

func (s *Service) TypeWithItems(ctx context.Context, code string) (db.DictType, []db.DictItem, error) {
	var typ db.DictType
	var items []db.DictItem
	err := s.store.WithTxOptions(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(q *db.Queries) error {
		var err error
		typ, err = q.DictionaryTypeByCode(ctx, code)
		if err != nil {
			return err
		}
		items, err = q.DictionaryItems(ctx, typ.ID)
		return err
	})
	return typ, items, dictionaryError(err, "Dict type")
}

func (s *Service) Items(ctx context.Context, typeID int64) ([]db.DictItem, error) {
	return s.store.Queries().DictionaryItems(ctx, typeID)
}

func (s *Service) CreateType(ctx context.Context, input TypeInput) (db.DictType, error) {
	if err := input.validate(true); err != nil {
		return db.DictType{}, err
	}
	id, err := s.id()
	if err != nil {
		return db.DictType{}, err
	}
	row, err := s.store.Queries().DictionaryCreateType(ctx, db.DictionaryCreateTypeParams{
		ID: id, Name: *input.Name, Code: *input.Code, Status: valueOr(input.Status, 1), Desc: text(input.Desc),
	})
	return row, dictionaryError(err, "Dict type")
}

func (s *Service) UpdateType(ctx context.Context, id int64, input TypeInput) (db.DictType, error) {
	if err := input.validate(false); err != nil {
		return db.DictType{}, err
	}
	row, err := s.store.Queries().DictionaryUpdateType(ctx, db.DictionaryUpdateTypeParams{
		ID: id, Name: text(input.Name), Code: text(input.Code), Status: int4(input.Status), Description: text(input.Desc),
	})
	return row, dictionaryError(err, "Dict type")
}

func (s *Service) DeleteType(ctx context.Context, id int64) error {
	n, err := s.store.Queries().DictionaryDeleteType(ctx, id)
	return deletionError(n, err, "Dict type")
}

func (s *Service) CreateItem(ctx context.Context, input ItemInput) (db.DictItem, error) {
	if err := input.validate(true); err != nil {
		return db.DictItem{}, err
	}
	id, err := s.id()
	if err != nil {
		return db.DictItem{}, err
	}
	row, err := s.store.Queries().DictionaryCreateItem(ctx, db.DictionaryCreateItemParams{
		ID: id, DictTypeID: *input.DictTypeID, Label: *input.Label, Value: *input.Value, Status: valueOr(input.Status, 1),
		Order: pgtype.Int4{Int32: valueOr(input.Order, 0), Valid: true}, CssClass: text(input.CSSClass), TagType: text(input.TagType), Desc: text(input.Desc),
	})
	return row, dictionaryError(err, "Dict item")
}

func (s *Service) UpdateItem(ctx context.Context, id int64, input ItemInput) (db.DictItem, error) {
	if err := input.validate(false); err != nil {
		return db.DictItem{}, err
	}
	row, err := s.store.Queries().DictionaryUpdateItem(ctx, db.DictionaryUpdateItemParams{
		ID: id, DictTypeID: pgtype.Int8{Int64: valueOr(input.DictTypeID, 0), Valid: input.DictTypeID != nil},
		Label: text(input.Label), Value: text(input.Value), ItemOrder: int4(input.Order), Status: int4(input.Status),
		CssClass: text(input.CSSClass), TagType: text(input.TagType), Description: text(input.Desc),
	})
	return row, dictionaryError(err, "Dict item")
}

func (s *Service) DeleteItem(ctx context.Context, id int64) error {
	n, err := s.store.Queries().DictionaryDeleteItem(ctx, id)
	return deletionError(n, err, "Dict item")
}

func (s *Service) id() (int64, error) {
	id, err := s.ids.NextID()
	if err == nil && id <= 0 {
		err = errors.New("invalid dictionary ID")
	}
	return id, err
}

func valueOr[T any](value *T, fallback T) T {
	if value != nil {
		return *value
	}
	return fallback
}

func text(value *string) pgtype.Text {
	s := valueOr(value, "")
	return pgtype.Text{String: s, Valid: s != ""}
}

func int4(value *int32) pgtype.Int4 {
	return pgtype.Int4{Int32: valueOr(value, 0), Valid: value != nil}
}

func deletionError(n int64, err error, resource string) error {
	if err == nil && n == 0 {
		err = pgx.ErrNoRows
	}
	return dictionaryError(err, resource)
}

func dictionaryError(err error, resource string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return &httpx.APIError{Code: http.StatusNotFound, Message: resource + " not found"}
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.ConstraintName {
		case "dict_types_code_unique":
			return &httpx.APIError{Code: http.StatusConflict, Message: "Dict type code already exists"}
		case "dict_items_type_value_unique":
			return &httpx.APIError{Code: http.StatusConflict, Message: "Dict item value already exists in this type", Cause: err}
		case "dict_items_dict_type_id_dict_types_id_fk":
			return &httpx.APIError{Code: http.StatusNotFound, Message: "Dict type not found"}
		}
	}
	return err
}
