// Package department manages the organization tree and its flat list.
package department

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

func (s *Service) Flat(ctx context.Context) ([]*Response, error) {
	rows, err := s.store.Queries().DepartmentList(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*Response, len(rows))
	for i, row := range rows {
		out[i] = response(row)
	}
	return out, nil
}

func (s *Service) List(ctx context.Context, _ security.Actor) ([]*Response, error) {
	rows, err := s.Flat(ctx)
	if err != nil {
		return nil, err
	}
	return tree(rows), nil
}

// SQL has already sorted siblings by order then numeric ID. The two passes
// link children without recursion and leave orphaned components unreachable.
func tree(rows []*Response) []*Response {
	byID := make(map[string]*Response, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	roots := make([]*Response, 0)
	for _, row := range rows {
		if row.ParentID == nil {
			roots = append(roots, row)
		} else if parent := byID[*row.ParentID]; parent != nil {
			parent.Children = append(parent.Children, row)
		}
	}
	return roots
}

func (s *Service) Get(ctx context.Context, _ security.Actor, id int64) (*Response, error) {
	row, err := s.store.Queries().DepartmentByID(ctx, id)
	if err != nil {
		return nil, adminform.Missing(err, "Department")
	}
	return response(row), nil
}

func (s *Service) Create(ctx context.Context, actor security.Actor, body adminform.Object) (*Response, error) {
	return s.save(ctx, actor, 0, body)
}

func (s *Service) Update(ctx context.Context, actor security.Actor, id int64, body adminform.Object) (*Response, error) {
	return s.save(ctx, actor, id, body)
}

func (s *Service) save(ctx context.Context, actor security.Actor, id int64, body adminform.Object) (*Response, error) {
	create := id == 0
	f, err := parse(body, create)
	if err != nil {
		return nil, err
	}
	action := "update"
	if create {
		action = "create"
	}
	var row db.Department
	err = s.policy.Run(ctx, actor, "dept:"+action, security.Targets{}, func(tx pgx.Tx, _ security.PolicyActor) (auditwrite.Event, error) {
		q := db.New(tx)
		if err := q.DepartmentLockTree(ctx); err != nil {
			return auditwrite.Event{}, err
		}
		var before db.Department
		var err error
		if !create {
			before, err = q.DepartmentForUpdate(ctx, id)
			if err != nil {
				return auditwrite.Event{}, adminform.Missing(err, "Department")
			}
		}
		if f.Code.Valid && f.Code.String != before.Code {
			exists, err := q.DepartmentCodeExists(ctx, f.Code.String)
			if err != nil {
				return auditwrite.Event{}, err
			}
			if exists {
				return auditwrite.Event{}, &httpx.APIError{Code: 409, Message: "Department code already exists"}
			}
		}
		if err := checkParent(ctx, q, id, f.parent); err != nil {
			return auditwrite.Event{}, err
		}
		var detail map[string]any
		if create {
			id, err = s.ids.NextID()
			if err != nil {
				return auditwrite.Event{}, err
			}
			row, err = q.DepartmentCreate(ctx, db.DepartmentCreateParams{ID: id, ParentID: adminform.Parent(f.parent), Name: f.Name.String, Code: f.Code.String, Leader: f.leader, Phone: f.phone, Email: f.email, Order: f.Order, Status: f.Status.Int32, Desc: f.Desc})
		} else {
			row, err = q.DepartmentUpdate(ctx, db.DepartmentUpdateParams{ID: id, ChangeParent: f.parent != nil, ParentID: adminform.Parent(f.parent), Name: f.Name, Code: f.Code, Leader: f.leader, Phone: f.phone, Email: f.email, SortOrder: f.Order, Status: f.Status, Description: f.Desc})
			fields := []string{}
			for _, name := range []string{"parentId", "name", "code", "leader", "phone", "email", "order", "status", "desc"} {
				if _, ok := body[name]; ok {
					fields = append(fields, name)
				}
			}
			detail = map[string]any{"fields": fields}
		}
		return auditwrite.Event{Module: "department", Action: action, TargetID: strconv.FormatInt(id, 10), Detail: detail}, err
	})
	if err != nil {
		return nil, err
	}
	return response(row), nil
}

func (s *Service) Delete(ctx context.Context, actor security.Actor, id int64) error {
	return s.policy.Run(ctx, actor, "dept:delete", security.Targets{}, func(tx pgx.Tx, _ security.PolicyActor) (auditwrite.Event, error) {
		q := db.New(tx)
		if err := q.DepartmentLockTree(ctx); err != nil {
			return auditwrite.Event{}, err
		}
		if _, err := q.DepartmentForUpdate(ctx, id); err != nil {
			return auditwrite.Event{}, adminform.Missing(err, "Department")
		}
		children, err := q.DepartmentHasChildren(ctx, adminform.Parent(&id))
		if err != nil {
			return auditwrite.Event{}, err
		}
		if children {
			return auditwrite.Event{}, &httpx.APIError{Code: 400, Message: "Cannot delete a department with child departments"}
		}
		_, err = q.DepartmentDelete(ctx, id)
		return auditwrite.Event{Module: "department", Action: "delete", TargetID: strconv.FormatInt(id, 10)}, err
	})
}
