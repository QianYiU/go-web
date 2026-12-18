package seed

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"go-web/server/internal/db"
)

func (s *Seeder) insertRBAC(ctx context.Context, q *db.Queries) (map[string]int64, error) {
	roleIDs := make(map[string]int64, len(initialCatalog.Roles))
	for _, role := range initialCatalog.Roles {
		id, err := s.ids.NextID()
		if err != nil {
			return nil, err
		}
		if err := q.SeedInsertRole(ctx, db.SeedInsertRoleParams{
			ID: id, Name: role.Name, Code: role.Code, SortOrder: role.Order,
			SystemKey: optionalText(role.SystemKey), Description: optionalText(role.Description),
		}); err != nil {
			return nil, err
		}
		roleIDs[role.Code] = id
	}
	for _, permission := range initialCatalog.Permissions {
		if err := s.insertPermission(ctx, q, permission); err != nil {
			return nil, err
		}
	}
	menuIDs := make(map[string]int64, len(initialCatalog.Menus))
	for _, menu := range initialCatalog.Menus {
		id, err := s.ensureMenu(ctx, q, menu, menuIDs[menu.Parent])
		if err != nil {
			return nil, err
		}
		menuIDs[menu.Code] = id
	}
	for _, grant := range initialCatalog.Grants {
		roles := []string{grant.Role}
		if err := q.SeedGrantPermissionsByCode(ctx, db.SeedGrantPermissionsByCodeParams{
			RoleCodes: roles, PermissionCodes: grant.Permissions,
		}); err != nil {
			return nil, err
		}
		if err := q.SeedGrantMenusByCode(ctx, db.SeedGrantMenusByCodeParams{
			RoleCodes: roles, MenuCodes: grant.Menus,
		}); err != nil {
			return nil, err
		}
	}
	return roleIDs, nil
}

func (s *Seeder) insertPermission(ctx context.Context, q *db.Queries, permission permission) error {
	id, err := s.ids.NextID()
	if err != nil {
		return err
	}
	return q.SeedEnsurePermission(ctx, db.SeedEnsurePermissionParams{
		ID: id, Name: permission.Name, Code: permission.Code, Type: permission.Type, SortOrder: permission.Order,
	})
}

func (s *Seeder) ensureMenu(ctx context.Context, q *db.Queries, menu menu, parentID int64) (int64, error) {
	id, err := s.ids.NextID()
	if err != nil {
		return 0, err
	}
	return q.SeedEnsureMenu(ctx, db.SeedEnsureMenuParams{
		ID: id, ParentID: optionalID(parentID), Name: menu.Name, Code: menu.Code, Type: menu.Type, SortOrder: menu.Order,
		Path: optionalText(menu.Path), Icon: optionalText(menu.Icon), Auth: optionalText(menu.Auth),
		Component: optionalText(menu.Component), Hidden: menu.Hidden, KeepAlive: menu.KeepAlive,
		Description: optionalText(menu.Description),
	})
}

func (s *Seeder) syncRBAC(ctx context.Context, q *db.Queries) error {
	if err := q.SeedMarkCanonicalRole(ctx); err != nil {
		return err
	}
	// Bootstrap grants only when a permission first becomes built-in. A
	// missing grant on an existing built-in may be an intentional revocation.
	var adminGrants, auditorGrants []string
	systemCodes := make([]string, 0, len(initialCatalog.Permissions))
	for _, permission := range initialCatalog.Permissions {
		code := permission.Code
		systemCodes = append(systemCodes, code)
		switch code {
		case "user:reset-password", "role:assign-access", "file:view", "file:manage-all":
		default:
			if !strings.HasPrefix(code, "scheduled-task:") && !strings.HasPrefix(code, "scheduled-task-run:") {
				continue
			}
		}
		system, err := q.SeedPermissionIsSystem(ctx, code)
		if errors.Is(err, pgx.ErrNoRows) {
			if err := s.insertPermission(ctx, q, permission); err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else if system {
			continue
		}
		adminGrants = append(adminGrants, code)
		if code == "scheduled-task:view" || code == "scheduled-task-run:view" {
			auditorGrants = append(auditorGrants, code)
		}
	}
	if err := q.SeedMarkSystemPermissions(ctx, systemCodes); err != nil {
		return err
	}
	if err := q.SeedGrantPermissionsByCode(ctx, db.SeedGrantPermissionsByCodeParams{
		RoleCodes: []string{"admin"}, IncludeSystemAdmin: true, PermissionCodes: adminGrants,
	}); err != nil {
		return err
	}
	if err := q.SeedGrantPermissionsByCode(ctx, db.SeedGrantPermissionsByCodeParams{
		RoleCodes: []string{"auditor"}, PermissionCodes: auditorGrants,
	}); err != nil {
		return err
	}
	if slices.Contains(adminGrants, "file:view") {
		if err := q.SeedGrantFileViewFromUpload(ctx); err != nil {
			return err
		}
	}
	return s.ensureTaskMenu(ctx, q)
}

var legacyMonitor = menu{
	entry: entry{Name: "系统监控", Code: "monitor", Order: 3},
	Icon:  "solar:monitor-bold-duotone",
}

func (s *Seeder) ensureTaskMenu(ctx context.Context, q *db.Queries) error {
	const taskCode = "monitor:scheduled-task"
	const catalogueCode = "monitor:cat"
	if _, err := q.SeedFindMenu(ctx, taskCode); !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	var catalogueMenu, taskMenu menu
	for _, menu := range initialCatalog.Menus {
		switch menu.Code {
		case catalogueCode:
			catalogueMenu = menu
		case taskCode:
			taskMenu = menu
		}
	}
	parentID, err := q.SeedFindMenu(ctx, catalogueCode)
	if errors.Is(err, pgx.ErrNoRows) {
		groupID, err := s.ensureMonitorGroup(ctx, q, catalogueMenu.Parent)
		if err != nil {
			return err
		}
		parentID, err = s.ensureMenu(ctx, q, catalogueMenu, groupID)
		if err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	if _, err = s.ensureMenu(ctx, q, taskMenu, parentID); err != nil {
		return err
	}
	return q.SeedGrantTaskMenu(ctx)
}

func (s *Seeder) ensureMonitorGroup(ctx context.Context, q *db.Queries, canonicalGroup string) (int64, error) {
	if id, err := q.SeedFindMenu(ctx, legacyMonitor.Code); !errors.Is(err, pgx.ErrNoRows) {
		return id, err
	}
	if id, err := q.SeedFindMenu(ctx, canonicalGroup); !errors.Is(err, pgx.ErrNoRows) {
		return id, err
	}
	return s.ensureMenu(ctx, q, legacyMonitor, 0)
}
