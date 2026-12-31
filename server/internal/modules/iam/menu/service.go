// Package menu manages menu entries and projects user and management trees.
package menu

import (
	"context"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"

	"go-web/server/internal/db"
	"go-web/server/internal/modules/iam/accessview"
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

func (s *Service) UserTree(ctx context.Context, userID int64) ([]*accessview.Menu, error) {
	return accessview.UserMenu(ctx, s.store.Queries(), userID)
}

func (s *Service) Tree(ctx context.Context) ([]*accessview.Menu, error) {
	rows, err := s.store.Queries().MenuList(ctx)
	if err != nil {
		return nil, err
	}
	return accessview.BuildMenuTree(rows), nil
}

func (s *Service) Get(ctx context.Context, id int64) (*accessview.Menu, error) {
	row, err := s.store.Queries().MenuByID(ctx, id)
	if err != nil {
		return nil, adminform.Missing(err, "Menu")
	}
	return accessview.MenuResponse(row), nil
}

func (s *Service) Create(ctx context.Context, actor security.Actor, body adminform.Object) (*accessview.Menu, error) {
	return s.save(ctx, actor, 0, body)
}

func (s *Service) Update(ctx context.Context, actor security.Actor, id int64, body adminform.Object) (*accessview.Menu, error) {
	return s.save(ctx, actor, id, body)
}

func (s *Service) save(ctx context.Context, actor security.Actor, id int64, body adminform.Object) (*accessview.Menu, error) {
	create := id == 0
	params, err := parse(body, create)
	if err != nil {
		return nil, err
	}
	action := "update"
	if create {
		action = "create"
	}
	var row db.Menu
	err = s.policy.Run(ctx, actor, "menu:"+action, security.Targets{}, func(tx pgx.Tx, _ security.PolicyActor) (auditwrite.Event, error) {
		q := db.New(tx)
		if err := q.MenuLockTree(ctx); err != nil {
			return auditwrite.Event{}, err
		}
		var before db.Menu
		var err error
		if !create {
			before, err = q.MenuByID(ctx, id)
			if err != nil {
				return auditwrite.Event{}, adminform.Missing(err, "Menu")
			}
		}
		if params.Code.Valid && params.Code.String != before.Code {
			exists, err := q.MenuCodeExists(ctx, params.Code.String)
			if err != nil {
				return auditwrite.Event{}, err
			}
			if exists {
				return auditwrite.Event{}, &httpx.APIError{Code: http.StatusConflict, Message: "Menu code already exists"}
			}
		}
		ancestors, err := checkParent(ctx, q, id, params.ParentID)
		if err != nil {
			return auditwrite.Event{}, err
		}
		if !create && params.ParentID.Valid && params.ParentID != before.ParentID {
			missing, err := q.MenuMoveMissingGrants(ctx, db.MenuMoveMissingGrantsParams{MenuID: id, AncestorIds: ancestors})
			if err != nil {
				return auditwrite.Event{}, err
			}
			if missing {
				return auditwrite.Event{}, &httpx.APIError{
					Code: http.StatusConflict, Message: "部分角色尚未获授目标父级菜单，请先调整角色授权后再移动",
				}
			}
		}
		if create {
			id, err = s.ids.NextID()
			if err != nil {
				return auditwrite.Event{}, err
			}
			row, err = q.MenuCreate(ctx, db.MenuCreateParams{
				ID: id, ParentID: params.ParentID, Name: params.Name.String, Code: params.Code.String, Type: params.Type.Int32,
				Path: params.Path, Icon: params.Icon, Component: params.Component, Redirect: params.Redirect,
				Order: params.SortOrder, Status: params.Status.Int32, Hidden: params.Hidden, Disabled: params.Disabled,
				KeepAlive: params.KeepAlive, Affix: params.Affix, ExternalLink: params.ExternalLink, Caption: params.Caption,
			})
			return auditwrite.Event{Module: "menu", Action: action, TargetID: strconv.FormatInt(id, 10)}, err
		}
		params.ID = id
		row, err = q.MenuUpdate(ctx, params)
		fields := []string{}
		for _, key := range []string{
			"parentId", "name", "code", "type", "path", "icon", "component", "redirect",
			"order", "status", "hidden", "disabled", "keepAlive", "affix", "externalLink", "caption",
		} {
			if _, ok := body[key]; ok {
				fields = append(fields, key)
			}
		}
		return auditwrite.Event{
			Module: "menu", Action: action, TargetID: strconv.FormatInt(id, 10),
			Detail: map[string]any{"fields": fields},
		}, adminform.Missing(err, "Menu")
	})
	if err != nil {
		return nil, err
	}
	return accessview.MenuResponse(row), nil
}

func (s *Service) Delete(ctx context.Context, actor security.Actor, id int64) error {
	return s.policy.Run(ctx, actor, "menu:delete", security.Targets{}, func(tx pgx.Tx, _ security.PolicyActor) (auditwrite.Event, error) {
		q := db.New(tx)
		if err := q.MenuLockTree(ctx); err != nil {
			return auditwrite.Event{}, err
		}
		children, err := q.MenuHasChildren(ctx, adminform.Parent(&id))
		if err != nil {
			return auditwrite.Event{}, err
		}
		if children {
			return auditwrite.Event{}, &httpx.APIError{Code: http.StatusBadRequest, Message: "Cannot delete a menu with child menus"}
		}
		_, err = q.MenuDelete(ctx, id)
		return auditwrite.Event{
			Module: "menu", Action: "delete", TargetID: strconv.FormatInt(id, 10),
		}, adminform.Missing(err, "Menu")
	})
}
