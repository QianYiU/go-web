package role

import (
	"encoding/json"
	"slices"
	"testing"

	"go-web/server/internal/shared/adminform"
)

func TestAssignmentIDs(t *testing.T) {
	if ids, err := parseIDs(adminform.Object{}, "menuIds"); err != nil || len(ids) != 0 {
		t.Fatal("missing array defaults to empty")
	}
	for _, value := range []string{`null`, `[1]`, `["0"]`, `[null]`, `["9223372036854775808"]`, `{}`} {
		if _, err := parseIDs(adminform.Object{"menuIds": json.RawMessage(value)}, "menuIds"); err == nil {
			t.Fatalf("accepted %s", value)
		}
	}
	ids, err := parseIDs(adminform.Object{"menuIds": json.RawMessage(`["00012","9223372036854775807"]`)}, "menuIds")
	if err != nil || !slices.Equal(ids, []int64{12, 9223372036854775807}) {
		t.Fatalf("IDs %v, %v", ids, err)
	}
}
