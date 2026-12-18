package permission

import (
	"context"

	"go-web/server/internal/db"
	"go-web/server/internal/shared/adminform"
)

func checkParent(ctx context.Context, q *db.Queries, id int64, parent *int64) error {
	if parent == nil || *parent == 0 {
		return nil
	}
	rows, err := q.PermissionAncestors(ctx, *parent)
	if err != nil {
		return err
	}
	path := make(map[int64]int64, len(rows))
	for _, row := range rows {
		path[row.ID] = row.ParentID.Int64
	}
	return adminform.CheckPath("Permission", id, *parent, path)
}
