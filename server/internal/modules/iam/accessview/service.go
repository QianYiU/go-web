// Package accessview projects the current user's grants for profile and menu
// responses. Authorization decisions belong to security.
package accessview

import (
	"context"
	"encoding/json"
	"fmt"

	"go-web/server/internal/db"
)

// Load reads an authenticated user's grants from a single SQL snapshot.
func Load(ctx context.Context, q *db.Queries, userID int64) (Relations, error) {
	rows, err := q.AccessViewSnapshot(ctx, userID)
	if err != nil {
		return Relations{}, err
	}
	out := Relations{Roles: []RelationItem{}, Permissions: []RelationItem{}}
	var menus []db.Menu
	for _, row := range rows {
		switch row.Kind {
		case "role":
			out.Roles = append(out.Roles, item(row.ID, row.Name, row.Code, row.Status, row.Desc, row.CreatedAt, row.UpdatedAt))
		case "permission":
			out.Permissions = append(out.Permissions, item(row.ID, row.Name, row.Code, row.Status, row.Desc, row.CreatedAt, row.UpdatedAt))
		case "menu":
			var menu db.Menu
			if err := json.Unmarshal(row.Menu, &menu); err != nil {
				return Relations{}, fmt.Errorf("decode menu grant %d: %w", row.ID, err)
			}
			menu.CreatedAt, menu.UpdatedAt = row.CreatedAt, row.UpdatedAt
			menus = append(menus, menu)
		default:
			return Relations{}, fmt.Errorf("unknown grant kind %q", row.Kind)
		}
	}
	out.Menu = BuildMenuTree(menus)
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
