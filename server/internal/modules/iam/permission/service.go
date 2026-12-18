// Package permission manages permission definitions. Only a system administrator
// with the specific route permission may modify the catalog.
package permission

import (
	"context"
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

func (s *Service) List(ctx context.Context, _ security.Actor) ([]Response, error) {
	rows, err := s.store.Queries().PermissionList(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Response, len(rows))
	for i, row := range rows {
		out[i] = response(row)
	}
	return out, nil
}

func (s *Service) Get(ctx context.Context, _ security.Actor, id int64) (Response, error) {
	row, err := s.store.Queries().PermissionByID(ctx, id)
	if err != nil {
		return Response{}, adminform.Missing(err, "Permission")
	}
	return response(row), nil
}

func (s *Service) Create(ctx context.Context, actor security.Actor, body adminform.Object) (Response, error) {
	return s.save(ctx, actor, 0, body)
}

func (s *Service) Update(ctx context.Context, actor security.Actor, id int64, body adminform.Object) (Response, error) {
	return s.save(ctx, actor, id, body)
}

func (s *Service) save(ctx context.Context, actor security.Actor, id int64, body adminform.Object) (Response, error) {
	create := id == 0
	f, err := body.Fields(create, 100)
	if err != nil {
		return Response{}, err
	}
	parent, err := body.ParentID("parentId")
	if err != nil {
		return Response{}, err
	}
	n, err := body.Int("type", 1, 3)
	if err != nil {
		return Response{}, err
	}
	kind := adminform.Number(n, create, 1)
	action := "update"
	if create {
		action = "create"
	}
	var row db.Permission
	err = s.policy.Run(ctx, actor, "permission:"+action, security.Targets{}, func(tx pgx.Tx, current security.PolicyActor) (auditwrite.Event, error) {
		if err := current.RequireSuperAdmin(); err != nil {
			return auditwrite.Event{}, err
		}
		q := db.New(tx)
		if !create {
			before, err := q.PermissionForUpdate(ctx, id)
			if err != nil {
				return auditwrite.Event{}, adminform.Missing(err, "Permission")
			}
			if f.Code.Valid && f.Code.String != before.Code {
				return auditwrite.Event{}, &httpx.APIError{Code: 400, Message: "Permission code cannot be changed"}
			}
		}
		if err := checkParent(ctx, q, id, parent); err != nil {
			return auditwrite.Event{}, err
		}
		var detail map[string]any
		var err error
		if create {
			id, err = s.ids.NextID()
			if err != nil {
				return auditwrite.Event{}, err
			}
			row, err = q.PermissionCreate(ctx, db.PermissionCreateParams{ID: id, ParentID: adminform.Parent(parent), Name: f.Name.String, Code: f.Code.String, Type: kind.Int32, Order: f.Order, Status: f.Status.Int32, Desc: f.Desc})
		} else {
			row, err = q.PermissionUpdate(ctx, db.PermissionUpdateParams{ID: id, ChangeParent: parent != nil, ParentID: adminform.Parent(parent), Name: f.Name, Type: kind, SortOrder: f.Order, Status: f.Status, Description: f.Desc})
			detail = f.Detail()
			if parent != nil {
				detail["parentId"] = adminform.ParentString(row.ParentID)
			}
			if kind.Valid {
				detail["type"] = kind.Int32
			}
		}
		return auditwrite.Event{Module: "permission", Action: action, TargetID: strconv.FormatInt(id, 10), Detail: detail}, err
	})
	if err != nil {
		return Response{}, err
	}
	return response(row), nil
}

func (s *Service) Delete(ctx context.Context, actor security.Actor, id int64) error {
	return s.policy.Run(ctx, actor, "permission:delete", security.Targets{}, func(tx pgx.Tx, current security.PolicyActor) (auditwrite.Event, error) {
		if err := current.RequireSuperAdmin(); err != nil {
			return auditwrite.Event{}, err
		}
		q := db.New(tx)
		row, err := q.PermissionForUpdate(ctx, id)
		if err != nil {
			return auditwrite.Event{}, adminform.Missing(err, "Permission")
		}
		if row.IsSystem {
			return auditwrite.Event{}, &httpx.APIError{Code: 400, Message: "Built-in permissions cannot be deleted; disable them instead"}
		}
		children, err := q.PermissionHasChildren(ctx, adminform.Parent(&id))
		if err != nil {
			return auditwrite.Event{}, err
		}
		if children {
			return auditwrite.Event{}, &httpx.APIError{Code: 400, Message: "Cannot delete a permission with child permissions"}
		}
		_, err = q.PermissionDelete(ctx, id)
		return auditwrite.Event{Module: "permission", Action: "delete", TargetID: strconv.FormatInt(id, 10)}, err
	})
}
