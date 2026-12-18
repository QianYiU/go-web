// Package role manages role assignments under the shared authorization policy.
package role

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"

	"go-web/server/internal/db"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/adminform"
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

func roleError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return &httpx.APIError{Code: http.StatusNotFound, Message: "Role not found"}
	}
	return err
}

func (s *Service) List(ctx context.Context, actor security.Actor) ([]Response, error) {
	rows, err := s.store.Queries().RoleList(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	actions, err := s.policy.ActionsForMany(ctx, actor, security.Role, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Response, len(rows))
	for i, row := range rows {
		out[i] = response(row)
		out[i].AllowedActions = append([]string{}, actions[row.ID]...)
	}
	return out, nil
}

func (s *Service) Get(ctx context.Context, actor security.Actor, id int64) (Response, error) {
	row, err := s.store.Queries().RoleByID(ctx, id)
	if err != nil {
		return Response{}, roleError(err)
	}
	actions, err := s.policy.ActionsForMany(ctx, actor, security.Role, []int64{id})
	if err != nil {
		return Response{}, err
	}
	out := response(row)
	out.AllowedActions = append([]string{}, actions[id]...)
	return out, nil
}

func (s *Service) Create(ctx context.Context, actor security.Actor, body adminform.Object) (Response, error) {
	f, err := body.Fields(true, 50)
	if err != nil {
		return Response{}, err
	}
	if f.Code.String == "super_admin" {
		return Response{}, &httpx.APIError{Code: 403, Message: "Reserved system role code"}
	}
	var row db.Role
	err = s.policy.Run(ctx, actor, "role:create", security.Targets{}, func(tx pgx.Tx, _ security.PolicyActor) (auditwrite.Event, error) {
		id, err := s.ids.NextID()
		if err != nil {
			return auditwrite.Event{}, err
		}
		row, err = db.New(tx).RoleCreate(ctx, db.RoleCreateParams{ID: id, Name: f.Name.String, Code: f.Code.String, Order: f.Order, Status: f.Status.Int32, Desc: f.Desc})
		return auditwrite.Event{Module: "role", Action: "create", TargetID: strconv.FormatInt(id, 10)}, err
	})
	if err != nil {
		return Response{}, err
	}
	return response(row), nil
}

func (s *Service) Update(ctx context.Context, actor security.Actor, id int64, body adminform.Object) (Response, error) {
	f, err := body.Fields(false, 50)
	if err != nil {
		return Response{}, err
	}
	var row db.Role
	err = s.policy.Run(ctx, actor, "role:update", security.Targets{RoleIDs: []int64{id}}, func(tx pgx.Tx, _ security.PolicyActor) (auditwrite.Event, error) {
		q := db.New(tx)
		before, err := q.RoleForUpdate(ctx, id)
		if err != nil {
			return auditwrite.Event{}, roleError(err)
		}
		if f.Code.Valid && f.Code.String != before.Code {
			return auditwrite.Event{}, &httpx.APIError{Code: 400, Message: "Role code cannot be changed"}
		}
		if before.SystemKey.Valid && f.Status.Valid && f.Status.Int32 == 0 {
			return auditwrite.Event{}, &httpx.APIError{Code: 403, Message: "System administrator role cannot be disabled"}
		}
		row, err = q.RoleUpdate(ctx, db.RoleUpdateParams{ID: id, Name: f.Name, SortOrder: f.Order, Status: f.Status, Description: f.Desc})
		return auditwrite.Event{Module: "role", Action: "update", TargetID: strconv.FormatInt(id, 10), Detail: f.Detail()}, err
	})
	if err != nil {
		return Response{}, err
	}
	return response(row), nil
}

func (s *Service) Delete(ctx context.Context, actor security.Actor, id int64) error {
	return s.policy.Run(ctx, actor, "role:delete", security.Targets{RoleIDs: []int64{id}}, func(tx pgx.Tx, _ security.PolicyActor) (auditwrite.Event, error) {
		q := db.New(tx)
		before, err := q.RoleForUpdate(ctx, id)
		if err != nil {
			return auditwrite.Event{}, roleError(err)
		}
		if before.SystemKey.Valid {
			return auditwrite.Event{}, &httpx.APIError{Code: 403, Message: "System administrator role cannot be deleted"}
		}
		_, err = q.RoleDelete(ctx, id)
		return auditwrite.Event{Module: "role", Action: "delete", TargetID: strconv.FormatInt(id, 10)}, err
	})
}
