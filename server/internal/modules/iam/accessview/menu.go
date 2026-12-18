package accessview

import (
	"cmp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
)

type Menu struct {
	ID           int64    `json:"id,string"`
	ParentID     *int64   `json:"parentId,string"`
	Name         string   `json:"name"`
	Code         string   `json:"code"`
	Type         int32    `json:"type"`
	Path         *string  `json:"path"`
	Icon         *string  `json:"icon"`
	Component    *string  `json:"component"`
	Redirect     *string  `json:"redirect"`
	Order        int32    `json:"order"`
	Status       int32    `json:"status"`
	Hidden       bool     `json:"hidden"`
	Disabled     bool     `json:"disabled"`
	KeepAlive    bool     `json:"keepAlive"`
	Affix        bool     `json:"affix"`
	ExternalLink *string  `json:"externalLink"`
	Caption      *string  `json:"caption"`
	Info         *string  `json:"info,omitempty"`
	Auth         []string `json:"auth,omitempty"`
	Desc         *string  `json:"desc,omitempty"`
	CreatedAt    string   `json:"createdAt"`
	UpdatedAt    string   `json:"updatedAt"`
	Children     []*Menu  `json:"children,omitempty"`
}

func text(v pgtype.Text) *string {
	if !v.Valid || v.String == "" {
		return nil
	}
	return &v.String
}

// MenuResponse projects one row without exposing database field names.
func MenuResponse(m db.Menu) *Menu {
	node := &Menu{
		ID: m.ID, Name: m.Name, Code: m.Code, Type: m.Type, Status: m.Status,
		Path: text(m.Path), Icon: text(m.Icon), Component: text(m.Component), Redirect: text(m.Redirect),
		Hidden: m.Hidden.Valid && m.Hidden.Bool, Disabled: m.Disabled.Valid && m.Disabled.Bool,
		KeepAlive: m.KeepAlive.Valid && m.KeepAlive.Bool, Affix: m.Affix.Valid && m.Affix.Bool,
		ExternalLink: text(m.ExternalLink), Caption: text(m.Caption), Info: text(m.Info), Desc: text(m.Desc),
		CreatedAt: timestamp(m.CreatedAt), UpdatedAt: timestamp(m.UpdatedAt),
	}
	if m.ParentID.Valid {
		node.ParentID = &m.ParentID.Int64
	}
	if m.Order.Valid {
		node.Order = m.Order.Int32
	}
	if m.Auth.Valid && m.Auth.String != "" {
		node.Auth = strings.Split(m.Auth.String, ",")
		for i, permission := range node.Auth {
			node.Auth[i] = strings.TrimSpace(permission)
		}
	}
	return node
}

// BuildMenuTree is shared with the management tree, so status filtering is
// left to the query. With one parent per ID, orphans and cycles cannot reach
// a null-parent root. Linking by ID avoids recursion even for deep trees.
func BuildMenuTree(rows []db.Menu) []*Menu {
	byID := make(map[int64]*Menu, len(rows))
	for _, row := range rows {
		if byID[row.ID] == nil {
			byID[row.ID] = MenuResponse(row)
		}
	}
	roots := make([]*Menu, 0)
	for _, node := range byID {
		if node.ParentID == nil {
			roots = append(roots, node)
		} else if parent := byID[*node.ParentID]; parent != nil {
			parent.Children = append(parent.Children, node)
		}
	}
	compare := func(a, b *Menu) int {
		return cmp.Or(cmp.Compare(a.Order, b.Order), cmp.Compare(a.ID, b.ID))
	}
	slices.SortFunc(roots, compare)
	for _, node := range byID {
		slices.SortFunc(node.Children, compare)
	}
	return roots
}
