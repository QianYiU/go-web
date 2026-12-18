// Package accessview projects the current user's grants for profile and menu
// responses. Authorization decisions belong to security.
package accessview

import (
	"context"

	"go-web/server/internal/db"
)

// Load reads grants for an already authenticated user. Pass the profile's
// repeatable-read transaction to read all parts from the same snapshot.
func Load(ctx context.Context, q *db.Queries, userID int64) (Relations, error) {
	roles, err := q.AccessViewRoles(ctx, userID)
	if err != nil {
		return Relations{}, err
	}
	if len(roles) == 0 {
		return Relations{Roles: []RelationItem{}, Permissions: []RelationItem{}, Menu: []*Menu{}}, nil
	}
	permissions, err := q.AccessViewPermissions(ctx, userID)
	if err != nil {
		return Relations{}, err
	}
	menu, err := UserMenu(ctx, q, userID)
	if err != nil {
		return Relations{}, err
	}
	out := Relations{Roles: make([]RelationItem, len(roles)), Permissions: make([]RelationItem, len(permissions)), Menu: menu}
	for i, r := range roles {
		out.Roles[i] = item(r.ID, r.Name, r.Code, r.Status, r.Desc, r.CreatedAt, r.UpdatedAt)
	}
	for i, p := range permissions {
		out.Permissions[i] = item(p.ID, p.Name, p.Code, p.Status, p.Desc, p.CreatedAt, p.UpdatedAt)
	}
	return out, nil
}

// UserMenu reads just the active menu grants for GET /menu.
func UserMenu(ctx context.Context, q *db.Queries, userID int64) ([]*Menu, error) {
	rows, err := q.AccessViewMenus(ctx, userID)
	if err != nil {
		return nil, err
	}
	return BuildMenuTree(rows), nil
}
