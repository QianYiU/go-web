package department

import (
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/shared/adminform"
)

type Response struct {
	adminform.Record
	ParentID *string     `json:"parentId"`
	Leader   *string     `json:"leader"`
	Phone    *string     `json:"phone"`
	Email    *string     `json:"email"`
	Children []*Response `json:"children,omitempty"`
}

func response(row db.Department) *Response {
	return &Response{Record: adminform.NewRecord(row.ID, row.Name, row.Code, row.Order, row.Status, row.Desc, row.CreatedAt, row.UpdatedAt),
		ParentID: adminform.ParentString(row.ParentID), Leader: adminform.Nullable(row.Leader), Phone: adminform.Nullable(row.Phone), Email: adminform.Nullable(row.Email)}
}

type input struct {
	adminform.Fields
	parent               *int64
	leader, phone, email pgtype.Text
}
