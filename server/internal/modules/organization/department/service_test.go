package department

import (
	"encoding/json"
	"testing"

	"go-web/server/internal/shared/adminform"
)

func TestDepartmentTree(t *testing.T) {
	node := func(id, parent string) *Response {
		r := &Response{Record: adminform.Record{ID: id}}
		if parent != "" {
			r.ParentID = &parent
		}
		return r
	}
	roots := tree([]*Response{node("4", "1"), node("10", "1"), node("1", ""), node("3", ""), node("5", "99"), node("6", "7"), node("7", "6")})
	if len(roots) != 2 || len(roots[0].Children) != 2 || roots[0].Children[0].ID != "4" || roots[0].Children[1].ID != "10" || roots[1].ID != "3" {
		t.Fatalf("unexpected hierarchy %+v", roots)
	}
	raw, err := json.Marshal(roots[1])
	var fields map[string]any
	if err != nil || json.Unmarshal(raw, &fields) != nil {
		t.Fatal("invalid tree JSON")
	}
	if _, ok := fields["children"]; ok {
		t.Fatal("leaf must omit children")
	}
}
