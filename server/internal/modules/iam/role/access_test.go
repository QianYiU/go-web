package role

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
)

func TestWithAncestors(t *testing.T) {
	ref := func(id, parent int64) db.RoleMenuParentsRow {
		return db.RoleMenuParentsRow{ID: id, ParentID: pgtype.Int8{Int64: parent, Valid: parent != 0}}
	}
	refs := []db.RoleMenuParentsRow{
		ref(12, 3), ref(3, 1), ref(4, 3), ref(1, 0),
		ref(5, 6), ref(6, 5), ref(7, 8),
	}
	for _, tc := range []struct {
		name           string
		selected, want []int64
		valid          bool
	}{
		{"shared parents", []int64{12, 4, 12, 3}, []int64{1, 3, 4, 12}, true},
		{"cycle terminates", []int64{5}, []int64{5, 6}, true},
		{"missing parent", []int64{7}, []int64{7, 8}, false},
		{"unknown selection retained for scope check", []int64{9, 3}, []int64{1, 3, 9}, false},
		{"empty", nil, []int64{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, valid := withAncestors(tc.selected, refs)
			if valid != tc.valid || !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, valid %t", got, valid)
			}
		})
	}
}

func TestAccessJSON(t *testing.T) {
	got, err := json.Marshal(Access{
		PermissionIDs: stringIDs([]int64{9223372036854775807}), MenuIDs: stringIDs(nil),
		AssignablePermissionIDs: stringIDs(nil), AssignableMenuIDs: stringIDs(nil),
	})
	if err != nil || string(got) != `{"permissionIds":["9223372036854775807"],"menuIds":[],"assignablePermissionIds":[],"assignableMenuIds":[]}` {
		t.Fatalf("unexpected contract %s, %v", got, err)
	}
}
