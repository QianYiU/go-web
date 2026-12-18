package permission

import (
	"go-web/server/internal/db"
	"go-web/server/internal/shared/adminform"
)

type Response struct {
	adminform.Record
	ParentID *string `json:"parentId"`
	Type     int32   `json:"type"`
}

func response(row db.Permission) Response {
	return Response{Record: adminform.NewRecord(row.ID, row.Name, row.Code, row.Order, row.Status, row.Desc, row.CreatedAt, row.UpdatedAt), ParentID: adminform.ParentString(row.ParentID), Type: row.Type}
}
