package account

import (
	"encoding/json"
	"testing"
)

func TestProfileInput(t *testing.T) {
	for _, raw := range []string{`{"role":"super_admin"}`, `{"status":1}`, `{"Email":"other@example.org"}`, `{"phone":null}`, `{"gender":1.5}`, `{"gender":"3"}`, `{"email":false}`} {
		var fields UpdateProfileInput
		if json.Unmarshal([]byte(raw), &fields) == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	var fields UpdateProfileInput
	if err := json.Unmarshal([]byte(`{"gender":"0","nickname":"","email":""}`), &fields); err != nil || fields.Gender == nil || *fields.Gender != 0 || fields.Nickname != nil || fields.Email != nil {
		t.Fatal("bad partial fields", err)
	}
}
