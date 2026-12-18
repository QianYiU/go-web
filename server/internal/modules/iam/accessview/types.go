package accessview

import "github.com/jackc/pgx/v5/pgtype"

// Relations can be embedded in a profile when includeAccess is requested.
type Relations struct {
	Roles       []RelationItem `json:"roles"`
	Permissions []RelationItem `json:"permissions"`
	Menu        []*Menu        `json:"menu"`
}

type RelationItem struct {
	ID        int64   `json:"id,string"`
	Name      string  `json:"name"`
	Code      string  `json:"code"`
	Status    int32   `json:"status"`
	Desc      *string `json:"desc"`
	CreatedAt string  `json:"createdAt"`
	UpdatedAt string  `json:"updatedAt"`
}

func timestamp(t pgtype.Timestamp) string {
	return t.Time.UTC().Format("2006-01-02T15:04:05.000Z")
}

func item(id int64, name, code string, status int32, desc pgtype.Text, created, updated pgtype.Timestamp) RelationItem {
	r := RelationItem{ID: id, Name: name, Code: code, Status: status, CreatedAt: timestamp(created), UpdatedAt: timestamp(updated)}
	if desc.Valid {
		r.Desc = &desc.String
	}
	return r
}
