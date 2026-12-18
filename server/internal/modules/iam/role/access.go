package role

import (
	"context"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"

	"go-web/server/internal/db"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/security"
)

// GetAccess requires role:view, even when the caller cannot manage the target.
func (s *Service) GetAccess(ctx context.Context, actor security.Actor, roleID int64) (Access, error) {
	current, err := s.policy.Scope(ctx, actor)
	if err != nil {
		return Access{}, err
	}
	if err := current.Require("role:view"); err != nil {
		return Access{}, err
	}
	return readAccess(ctx, s.store.Queries(), current, roleID)
}

func readAccess(ctx context.Context, q *db.Queries, actor security.PolicyActor, roleID int64) (Access, error) {
	row, err := q.RoleAccess(ctx, db.RoleAccessParams{RoleID: roleID, AllGrants: actor.IsSuperAdmin})
	if err != nil {
		return Access{}, roleError(err)
	}
	permissions, menus := actor.PermissionIDs, actor.MenuIDs
	if actor.IsSuperAdmin {
		permissions, menus = row.AllPermissionIds, row.AllMenuIds
	}
	return Access{
		PermissionIDs:           stringIDs(row.PermissionIds),
		MenuIDs:                 stringIDs(row.MenuIds),
		AssignablePermissionIDs: stringIDs(permissions),
		AssignableMenuIDs:       stringIDs(menus),
	}, nil
}

// UpdateAccess returns the persisted grants only after the mandatory audit
// record and both sets of assignments have committed together.
func (s *Service) UpdateAccess(ctx context.Context, actor security.Actor, roleID int64, input Assignments) (Access, error) {
	var result Access
	targets := security.Targets{RoleIDs: []int64{roleID}}
	err := s.policy.Run(ctx, actor, "role:assign-access", targets, func(tx pgx.Tx, current security.PolicyActor) (auditwrite.Event, error) {
		q := db.New(tx)
		if _, err := q.RoleLockForAccess(ctx, roleID); err != nil {
			return auditwrite.Event{}, roleError(err)
		}
		grants, err := validateAssignments(ctx, q, current, input)
		if err != nil {
			return auditwrite.Event{}, err
		}
		if err := replaceAssignments(ctx, q, roleID, grants); err != nil {
			return auditwrite.Event{}, err
		}
		result, err = readAccess(ctx, q, current, roleID)
		if err != nil {
			return auditwrite.Event{}, err
		}
		return auditwrite.Event{
			Module: "role", Action: "assign-access", TargetID: strconv.FormatInt(roleID, 10),
			Detail: map[string]any{"permissionIds": result.PermissionIDs, "menuIds": result.MenuIDs},
		}, nil
	})
	if err != nil {
		return Access{}, err
	}
	return result, nil
}

// withAncestors visits each reachable menu at most once, including when
// multiple leaves share a parent or a legacy parent chain contains a cycle.
func withAncestors(ids []int64, refs []db.RoleMenuParentsRow) ([]int64, bool) {
	parents := make(map[int64]int64, len(refs))
	for _, row := range refs {
		parents[row.ID] = row.ParentID.Int64
	}
	seen := make(map[int64]bool, len(ids))
	result := make([]int64, 0, len(ids))
	valid := true
	for _, id := range ids {
		for !seen[id] {
			seen[id] = true
			result = append(result, id)
			parent, exists := parents[id]
			if !exists {
				valid = false
			}
			if parent == 0 {
				break
			}
			id = parent
		}
	}
	slices.Sort(result)
	return result, valid
}

func replaceAssignments(ctx context.Context, q *db.Queries, roleID int64, grants Assignments) error {
	if err := q.RoleClearPermissions(ctx, roleID); err != nil {
		return err
	}
	if err := q.RoleClearMenus(ctx, roleID); err != nil {
		return err
	}
	if len(grants.PermissionIDs) > 0 {
		if err := q.RoleGrantPermissions(ctx, db.RoleGrantPermissionsParams{RoleID: roleID, Ids: grants.PermissionIDs}); err != nil {
			return err
		}
	}
	if len(grants.MenuIDs) > 0 {
		return q.RoleGrantMenus(ctx, db.RoleGrantMenusParams{RoleID: roleID, Ids: grants.MenuIDs})
	}
	return nil
}
