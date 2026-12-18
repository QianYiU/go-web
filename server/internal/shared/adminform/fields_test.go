package adminform

import (
	"encoding/json"
	"strings"
	"testing"
)

func object(t *testing.T, input string) Object {
	t.Helper()
	var body Object
	if err := json.Unmarshal([]byte(input), &body); err != nil {
		t.Fatal(err)
	}
	return body
}

func TestPartialFields(t *testing.T) {
	create, err := object(t, `{"name":"name","code":"test","extra":true}`).Fields(true, 50)
	if err != nil || !create.Status.Valid || create.Status.Int32 != 1 || !create.Order.Valid || create.Order.Int32 != 0 {
		t.Fatalf("create defaults %+v, %v", create, err)
	}
	partial, err := object(t, `{"desc":"","name":"updated","systemKey":"super_admin"}`).Fields(false, 50)
	if err != nil || partial.Status.Valid || partial.Order.Valid || partial.Desc.Valid || partial.Name.String != "updated" || len(partial.Detail()) != 1 {
		t.Fatalf("patch %+v, %v", partial, err)
	}
	zero, err := object(t, `{"status":"0","order":" -12 "}`).Fields(false, 50)
	if err != nil || !zero.Status.Valid || zero.Status.Int32 != 0 || zero.Order.Int32 != -12 {
		t.Fatalf("numeric patch %+v, %v", zero, err)
	}
	for _, input := range []string{`{"name":null}`, `{"code":""}`, `{"status":2}`, `{"order":2147483648}`, `{"order":0.1}`, `{"desc":true}`, `{"name":"` + strings.Repeat("🌲", 51) + `"}`} {
		if _, err = object(t, input).Fields(false, 50); err == nil {
			t.Fatalf("accepted %s", input)
		}
	}
	if _, err = object(t, `{"name":"x"}`).Fields(true, 50); err == nil {
		t.Fatal("creation requires code")
	}
}

func TestParentID(t *testing.T) {
	for _, input := range []string{`{}`, `{"parentId":""}`} {
		if id, err := object(t, input).ParentID("parentId"); err != nil || id != nil {
			t.Fatalf("parent must be untouched: %s", input)
		}
	}
	if id, err := object(t, `{"parentId":null}`).ParentID("parentId"); err != nil || id == nil || Parent(id).Valid {
		t.Fatal("null must clear parent")
	}
	if id, err := object(t, `{"parentId":"00123"}`).ParentID("parentId"); err != nil || id == nil || *id != 123 {
		t.Fatal("numeric string must set parent")
	}
	for _, input := range []string{`{"parentId":"0"}`, `{"parentId":123}`, `{"parentId":"9223372036854775808"}`} {
		if _, err := object(t, input).ParentID("parentId"); err == nil {
			t.Fatalf("accepted %s", input)
		}
	}
}

func TestCheckPath(t *testing.T) {
	for _, tc := range []struct {
		name    string
		path    map[int64]int64
		message string
	}{
		{"valid", map[int64]int64{2: 3, 3: 0}, ""},
		{"descendant", map[int64]int64{2: 3, 3: 1, 1: 0}, "descendant"},
		{"missing", nil, "does not exist"},
		{"orphan", map[int64]int64{2: 3}, "invalid parent"},
		{"existing cycle", map[int64]int64{2: 3, 3: 4, 4: 3}, "cyclic"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckPath("Department", 1, 2, tc.path)
			if (err == nil) != (tc.message == "") || err != nil && !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("error %v", err)
			}
		})
	}
	if err := CheckPath("Permission", 1, 1, map[int64]int64{1: 0}); err == nil {
		t.Fatal("allowed own parent")
	}
}
