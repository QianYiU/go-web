package menu

import (
	"bytes"
	"context"
	"encoding/json"
	"math"

	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/shared/adminform"
)

func parse(body adminform.Object, create bool) (db.MenuUpdateParams, error) {
	var p db.MenuUpdateParams
	for _, field := range []struct {
		key      string
		max      int
		required bool
		value    *pgtype.Text
	}{
		{"name", 100, true, &p.Name},
		{"code", 50, true, &p.Code},
		{"path", 255, false, &p.Path},
		{"icon", 100, false, &p.Icon},
		{"component", 255, false, &p.Component},
		{"redirect", 255, false, &p.Redirect},
		{"externalLink", 500, false, &p.ExternalLink},
		{"caption", 200, false, &p.Caption},
	} {
		value, err := body.Text(field.key, field.max, create && field.required, !field.required)
		if err != nil {
			return p, err
		}
		*field.value = value
	}
	parent, err := body.ParentID("parentId")
	if err != nil {
		return p, err
	}
	p.ChangeParent, p.ParentID = parent != nil, adminform.Parent(parent)

	menuType, err := body.Int("type", 0, 3)
	if err != nil {
		return p, err
	}
	if create && menuType == nil {
		return p, adminform.Invalid("type", "Required")
	}
	order, err := body.Int("order", math.MinInt32, math.MaxInt32)
	if err != nil {
		return p, err
	}
	status, err := body.Int("status", 0, 1)
	if err != nil {
		return p, err
	}
	p.Type = adminform.Number(menuType, create, 0)
	p.SortOrder = adminform.Number(order, create, 0)
	p.Status = adminform.Number(status, create, 1)

	p.Hidden = flag(body["hidden"], create)
	p.Disabled = flag(body["disabled"], create)
	p.KeepAlive = flag(body["keepAlive"], create)
	p.Affix = flag(body["affix"], create)
	return p, nil
}

// Menu flag input uses the truthiness rules of z.coerce.boolean().
func flag(raw json.RawMessage, create bool) pgtype.Bool {
	if raw == nil {
		return pgtype.Bool{Valid: create}
	}
	// BindJSON has already validated the raw JSON value. UseNumber avoids an
	// overflow error during decoding when a large number represents true.
	var value any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	_ = d.Decode(&value)
	var enabled bool
	switch value := value.(type) {
	case nil:
	case bool:
		enabled = value
	case json.Number:
		number, _ := value.Float64()
		enabled = number != 0
	case string:
		enabled = value != ""
	default:
		enabled = true
	}
	return pgtype.Bool{Bool: enabled, Valid: true}
}

func checkParent(ctx context.Context, q *db.Queries, id int64, parent pgtype.Int8) ([]int64, error) {
	if !parent.Valid {
		return nil, nil
	}
	rows, err := q.MenuAncestors(ctx, parent.Int64)
	if err != nil {
		return nil, err
	}
	path := make(map[int64]int64, len(rows))
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		path[row.ID] = row.ParentID.Int64
		ids = append(ids, row.ID)
	}
	if err := adminform.CheckPath("Menu", id, parent.Int64, path); err != nil {
		return nil, err
	}
	return ids, nil
}
