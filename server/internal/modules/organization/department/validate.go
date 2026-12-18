package department

import (
	"context"
	"strings"

	"go-web/server/internal/db"
	"go-web/server/internal/shared/adminform"
	"go-web/server/internal/shared/identity"
)

func parse(body adminform.Object, create bool) (input, error) {
	var f input
	var err error
	if f.Fields, err = body.Fields(create, 50); err != nil {
		return f, err
	}
	if f.parent, err = body.ParentID("parentId"); err != nil {
		return f, err
	}
	if f.leader, err = body.Text("leader", 50, false, true); err != nil {
		return f, err
	}
	if f.phone, err = body.Text("phone", 20, false, true); err != nil {
		return f, err
	}
	if f.email, err = body.Text("email", 255, false, true); err != nil {
		return f, err
	}
	if f.email.Valid {
		// This is contact information. Validate without normalizing or trimming.
		if _, ok := identity.NormalizeEmail(f.email.String); !ok || strings.TrimSpace(f.email.String) != f.email.String {
			return f, adminform.Invalid("email", "Invalid email format")
		}
	}
	return f, nil
}

func checkParent(ctx context.Context, q *db.Queries, id int64, parent *int64) error {
	if parent == nil || *parent == 0 {
		return nil
	}
	rows, err := q.DepartmentAncestors(ctx, *parent)
	if err != nil {
		return err
	}
	path := make(map[int64]int64, len(rows))
	for _, row := range rows {
		path[row.ID] = row.ParentID.Int64
	}
	return adminform.CheckPath("Department", id, *parent, path)
}
