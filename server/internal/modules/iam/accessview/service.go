// Package accessview projects the current user's grants for profile and menu
// responses. Authorization decisions belong to security.
package accessview

import (
	"context"
	"encoding/json"

	"go-web/server/internal/db"
)

// Load reads an authenticated user's grants from a single SQL snapshot.
func Load(ctx context.Context, q *db.Queries, userID int64) (Relations, error) {
	data, err := q.AccessViewSnapshot(ctx, userID)
	if err != nil {
		return Relations{}, err
	}
	var grants struct {
		Roles       []db.Role
		Permissions []db.Permission
		Menus       []db.Menu
	}
	if err := json.Unmarshal(data, &grants); err != nil {
		return Relations{}, err
	}
	out := Relations{
		Roles: make([]RelationItem, len(grants.Roles)), Permissions: make([]RelationItem, len(grants.Permissions)),
		Menu: BuildMenuTree(grants.Menus),
	}
	for i, r := range grants.Roles {
		out.Roles[i] = item(r.ID, r.Name, r.Code, r.Status, r.Desc, r.CreatedAt, r.UpdatedAt)
	}
	for i, p := range grants.Permissions {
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
