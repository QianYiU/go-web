package security

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"

	"go-web/server/internal/db"
	"go-web/server/internal/shared/httpx"
)

type Kind string

const (
	User Kind = "user"
	Role Kind = "role"
)

type scope struct {
	protected     bool
	system        bool
	permissionIDs []int64
}

func contained(required, available []int64) bool {
	set := make(map[int64]struct{}, len(available))
	for _, id := range available {
		set[id] = struct{}{}
	}
	for _, id := range required {
		if _, ok := set[id]; !ok {
			return false
		}
	}
	return true
}

// CanGrant checks delegation after the caller validates the submitted IDs
// and includes required menu ancestors.
func (a PolicyActor) CanGrant(permissions, menus []int64) bool {
	return a.IsSuperAdmin || (contained(permissions, a.PermissionIDs) && contained(menus, a.MenuIDs))
}

func (a PolicyActor) canManage(s scope) bool {
	return a.IsSuperAdmin || (!s.protected && contained(s.permissionIDs, a.PermissionIDs))
}

func scopes(ctx context.Context, q *db.Queries, kind Kind, ids []int64) (map[int64]scope, error) {
	result := make(map[int64]scope, len(ids))
	switch kind {
	case User:
		rows, err := q.SecurityUserScopes(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			result[row.ID] = scope{protected: row.Protected, permissionIDs: row.PermissionIds}
		}
	case Role:
		rows, err := q.SecurityRoleScopes(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			result[row.ID] = scope{protected: row.Protected, system: row.SystemKey.Valid, permissionIDs: row.PermissionIds}
		}
	default:
		return nil, errors.New("invalid management scope")
	}
	return result, nil
}

func checkTargets(ctx context.Context, q *db.Queries, actor PolicyActor, kind Kind, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	targets, err := scopes(ctx, q, kind, ids)
	if err != nil {
		return err
	}
	for _, id := range ids {
		target, ok := targets[id]
		if !ok {
			return &httpx.APIError{Code: http.StatusNotFound, Message: string(kind) + " not found"}
		}
		if !actor.canManage(target) {
			return forbidden("Target " + string(kind) + " is outside your management scope")
		}
	}
	return nil
}

// AssertCanDisableUser must run inside Run before disabling or removing a user.
// The policy lock serializes competing last-administrator checks.
func AssertCanDisableUser(ctx context.Context, tx pgx.Tx, id int64) error {
	q := db.New(tx)
	targets, err := scopes(ctx, q, User, []int64{id})
	if err != nil {
		return err
	}
	target, ok := targets[id]
	if !ok {
		return &httpx.APIError{Code: http.StatusNotFound, Message: "User not found"}
	}
	if !target.protected {
		return nil
	}
	other, err := q.SecurityOtherAdmin(ctx, id)
	if err != nil {
		return err
	}
	if !other {
		return forbidden("The last active system administrator cannot be disabled")
	}
	return nil
}

// ActionsForMany loads all target assignments in one batch. The result is a
// UI hint only. Writes must repeat the check under the policy lock.
func (p *Policy) ActionsForMany(ctx context.Context, actor Actor, kind Kind, ids []int64) (map[int64][]string, error) {
	result := make(map[int64][]string, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	q := p.store.Queries()
	current, err := resolve(ctx, q, actor, true)
	if err != nil {
		return nil, err
	}
	targets, err := scopes(ctx, q, kind, ids)
	if err != nil {
		return nil, err
	}
	for id, target := range targets {
		result[id] = current.actions(kind, id, target)
	}
	return result, nil
}

func (a PolicyActor) actions(kind Kind, id int64, target scope) []string {
	actions := []string{}
	if !a.canManage(target) {
		return actions
	}
	if slices.Contains(a.Permissions, string(kind)+":update") {
		actions = append(actions, "update")
	}
	if !target.system && slices.Contains(a.Permissions, string(kind)+":delete") && !(kind == User && id == a.ID) {
		actions = append(actions, "delete")
	}
	if kind == Role && slices.Contains(a.Permissions, "role:assign-access") {
		actions = append(actions, "assignAccess")
	}
	if kind == User && id != a.ID && slices.Contains(a.Permissions, "user:reset-password") {
		actions = append(actions, "resetPassword")
	}
	return actions
}
