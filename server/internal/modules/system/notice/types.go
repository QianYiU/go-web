package notice

import (
	"go-web/server/internal/db"
	"go-web/server/internal/shared/adminform"
	"go-web/server/internal/shared/httpx"
)

type Response struct {
	ID        int64   `json:"id,string"`
	Title     string  `json:"title"`
	Content   string  `json:"content"`
	Type      int32   `json:"type"`
	Status    int32   `json:"status"`
	CreatedBy *string `json:"createdBy"`
	CreatedAt string  `json:"createdAt"`
	UpdatedAt string  `json:"updatedAt"`
}

func response(row db.Notice) Response {
	return Response{
		ID: row.ID, Title: row.Title, Content: row.Content, Type: row.Type, Status: row.Status,
		CreatedBy: adminform.ParentString(row.CreatedBy), CreatedAt: httpx.ISO(row.CreatedAt.Time),
		UpdatedAt: httpx.ISO(row.UpdatedAt.Time),
	}
}
