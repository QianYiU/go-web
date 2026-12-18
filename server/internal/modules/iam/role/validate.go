package role

import (
	"context"
	"net/http"
	"slices"

	"go-web/server/internal/db"
	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/shared/security"
)

func validateAssignments(ctx context.Context, q *db.Queries, actor security.PolicyActor, input Assignments) (Assignments, error) {
	permissions := slices.Clone(input.PermissionIDs)
	slices.Sort(permissions)
	permissions = slices.Compact(permissions)
	var menus []int64
	validMenus := true
	if len(input.MenuIDs) != 0 {
		refs, err := q.RoleMenuParents(ctx)
		if err != nil {
			return Assignments{}, err
		}
		menus, validMenus = withAncestors(input.MenuIDs, refs)
	}
	// Check the expanded set before reporting missing IDs, matching Nest's
	// 403 for an out-of-scope assignment even if the ID does not exist.
	if !actor.CanGrant(permissions, menus) {
		return Assignments{}, &httpx.APIError{Code: http.StatusForbidden, Message: "Assignments exceed your current access"}
	}
	if len(permissions) != 0 {
		count, err := q.RoleCountPermissions(ctx, permissions)
		if err != nil {
			return Assignments{}, err
		}
		if count != int64(len(permissions)) {
			return Assignments{}, &httpx.APIError{Code: http.StatusBadRequest, Message: "Invalid permission IDs"}
		}
	}
	if !validMenus {
		return Assignments{}, &httpx.APIError{Code: http.StatusBadRequest, Message: "Invalid menu IDs"}
	}
	return Assignments{PermissionIDs: permissions, MenuIDs: menus}, nil
}
