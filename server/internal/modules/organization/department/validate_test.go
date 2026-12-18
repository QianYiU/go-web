package department

import (
	"encoding/json"
	"testing"

	"go-web/server/internal/shared/adminform"
)

func TestDepartmentContact(t *testing.T) {
	var body adminform.Object
	if err := json.Unmarshal([]byte(`{"email":"Owner@Example.com","leader":"","phone":""}`), &body); err != nil {
		t.Fatal(err)
	}
	f, err := parse(body, false)
	if err != nil || f.email.String != "Owner@Example.com" || f.leader.Valid || f.phone.Valid {
		t.Fatalf("invalid contact %+v %v", f, err)
	}
	body["email"] = json.RawMessage(`" info@example.com"`)
	if _, err = parse(body, false); err == nil {
		t.Fatal("unexpected email normalization")
	}
}
