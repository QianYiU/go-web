package role

import (
	"strconv"

	"go-web/server/internal/db"
	"go-web/server/internal/shared/adminform"
)

// Assignments replaces both sets. An omitted set is cleared.
type Assignments struct {
	PermissionIDs []int64
	MenuIDs       []int64
}

type Access struct {
	PermissionIDs           []string `json:"permissionIds"`
	MenuIDs                 []string `json:"menuIds"`
	AssignablePermissionIDs []string `json:"assignablePermissionIds"`
	AssignableMenuIDs       []string `json:"assignableMenuIds"`
}

func stringIDs(ids []int64) []string {
	values := make([]string, len(ids))
	for i, id := range ids {
		values[i] = strconv.FormatInt(id, 10)
	}
	return values
}

type Response struct {
	adminform.Record
	SystemKey      *string  `json:"systemKey"`
	AllowedActions []string `json:"allowedActions,omitzero"`
}

func response(row db.Role) Response {
	return Response{Record: adminform.NewRecord(row.ID, row.Name, row.Code, row.Order, row.Status, row.Desc, row.CreatedAt, row.UpdatedAt),
		SystemKey: adminform.Nullable(row.SystemKey)}
}
