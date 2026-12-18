// Package sysconfig provides system configuration reads and audited mutations.
package sysconfig

import (
	"context"
	"errors"
	"net/http"
	"strconv"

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
	store  *store.Store
	policy *security.Policy
	ids    auditwrite.IDSource
}

func New(s *store.Store, policy *security.Policy, ids auditwrite.IDSource) *Service {
	return &Service{store: s, policy: policy, ids: ids}
}

func (s *Service) FindAll(ctx context.Context) ([]db.SysConfig, error) {
	rows, err := s.store.Queries().SysConfigList(ctx)
	if err == nil && rows == nil {
		rows = []db.SysConfig{}
	}
	return rows, err
}

func (s *Service) FindByID(ctx context.Context, id int64) (db.SysConfig, error) {
	row, err := s.store.Queries().SysConfigByID(ctx, id)
	return row, notFound(err)
}

func (s *Service) FindByKey(ctx context.Context, key string) (db.SysConfig, error) {
	row, err := s.store.Queries().SysConfigByKey(ctx, key)
	return row, notFound(err)
}

func (s *Service) Create(ctx context.Context, actor security.Actor, input CreateInput) (db.SysConfig, error) {
	if err := validateInput(UpdateInput{
		Name: &input.Name, Key: &input.Key, Value: &input.Value, Type: input.Type, Desc: &input.Desc,
	}); err != nil {
		return db.SysConfig{}, err
	}
	configType := "string"
	if input.Type != nil {
		configType = *input.Type
	}
	var created db.SysConfig
	err := s.policy.Run(ctx, actor, "config:update", security.Targets{}, func(tx pgx.Tx, _ security.PolicyActor) (auditwrite.Event, error) {
		if protectedKey(input.Key) {
			return auditwrite.Event{}, businessError("This configuration key is reserved")
		}
		id, err := s.ids.NextID()
		if err != nil {
			return auditwrite.Event{}, err
		}
		if id <= 0 {
			return auditwrite.Event{}, errors.New("invalid system configuration ID")
		}
		created, err = db.New(tx).SysConfigCreate(ctx, db.SysConfigCreateParams{
			ID: id, Name: input.Name, Key: input.Key, Value: input.Value, Type: configType,
			Desc: pgtype.Text{String: input.Desc, Valid: input.Desc != ""},
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return auditwrite.Event{}, keyConflict()
		}
		return configEvent("create", id, map[string]any{"key": input.Key, "type": configType}), err
	})
	if err != nil {
		return db.SysConfig{}, err
	}
	return created, nil
}

func (s *Service) Update(ctx context.Context, actor security.Actor, id int64, input UpdateInput) (db.SysConfig, error) {
	if err := validateInput(input); err != nil {
		return db.SysConfig{}, err
	}
	var updated db.SysConfig
	err := s.policy.Run(ctx, actor, "config:update", security.Targets{}, func(tx pgx.Tx, _ security.PolicyActor) (auditwrite.Event, error) {
		q := db.New(tx)
		current, err := q.SysConfigByIDForUpdate(ctx, id)
		if err != nil {
			return auditwrite.Event{}, notFound(err)
		}
		next, changedFields, err := applyUpdate(current, input)
		if err != nil {
			return auditwrite.Event{}, err
		}
		updated, err = q.SysConfigUpdate(ctx, db.SysConfigUpdateParams{
			ID: id, Name: next.Name, Key: next.Key, Value: next.Value, Type: next.Type, Desc: next.Desc,
		})
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "sys_configs_key_unique" {
				return auditwrite.Event{}, keyConflict()
			}
			return auditwrite.Event{}, err
		}
		detail := map[string]any{"key": current.Key, "changedFields": changedFields}
		if current.Key == RegisterEnabledKey {
			detail["oldEnabled"] = current.Value == "true"
			detail["newEnabled"] = updated.Value == "true"
		}
		return configEvent("update", id, detail), nil
	})
	if err != nil {
		return db.SysConfig{}, err
	}
	return updated, nil
}

func (s *Service) Delete(ctx context.Context, actor security.Actor, id int64) error {
	return s.policy.Run(ctx, actor, "config:update", security.Targets{}, func(tx pgx.Tx, _ security.PolicyActor) (auditwrite.Event, error) {
		q := db.New(tx)
		current, err := q.SysConfigByIDForUpdate(ctx, id)
		if err != nil {
			return auditwrite.Event{}, notFound(err)
		}
		if current.IsBuiltIn || protectedKey(current.Key) {
			return auditwrite.Event{}, businessError("Cannot delete built-in config")
		}
		if err := q.SysConfigDelete(ctx, id); err != nil {
			return auditwrite.Event{}, err
		}
		return configEvent("delete", id, map[string]any{"key": current.Key}), nil
	})
}

func configEvent(action string, id int64, detail map[string]any) auditwrite.Event {
	return auditwrite.Event{Module: "sys-config", Action: action, TargetID: strconv.FormatInt(id, 10), Detail: detail}
}

func businessError(message string) error {
	return &httpx.APIError{Code: http.StatusBadRequest, Message: message}
}

func keyConflict() error {
	return &httpx.APIError{Code: http.StatusConflict, Message: "Config key already exists"}
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return &httpx.APIError{Code: http.StatusNotFound, Message: "Config not found"}
	}
	return err
}
