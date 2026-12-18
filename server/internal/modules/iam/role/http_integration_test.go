package role

import (
	"reflect"
	"testing"

	"go-web/server/internal/shared/adminform/admintest"
)

func TestRoleHTTPPostgres(t *testing.T) {
	f := admintest.New(t, New)
	f.Do(t, "owner", "POST", "/role", `{"name":"Reserved","code":"super_admin"}`, 403)
	f.Do(t, "owner", "PUT", "/role/1", `{"status":0}`, 403)
	f.Do(t, "owner", "DELETE", "/role/1", "", 403)
	f.Do(t, "manager", "PUT", "/role/1", `{"name":"change"}`, 403)
	input := `{"name":"Test","code":"test","status":0,"order":"7","systemKey":"super_admin"}`
	row := f.Do(t, "owner", "POST", "/role", input, 201).(map[string]any)
	if row["systemKey"] != nil || row["allowedActions"] != nil {
		t.Fatalf("unexpected role response %v", row)
	}
	id := row["id"].(string)
	path := "/role/" + id
	f.Do(t, "owner", "POST", "/role", input, 409)
	f.Do(t, "owner", "PUT", path, `{"code":"changed"}`, 400)
	row = f.Do(t, "owner", "PUT", path, `{"name":"Updated"}`, 200).(map[string]any)
	if row["status"] != float64(0) || row["order"] != float64(7) || row["name"] != "Updated" {
		t.Fatalf("partial update %v", row)
	}
	rows := f.Do(t, "owner", "GET", "/role", "", 200).([]any)
	if len(rows) != 3 || rows[0].(map[string]any)["id"] != id {
		t.Fatalf("list %v", rows)
	}
	row = f.Do(t, "owner", "GET", path, "", 200).(map[string]any)
	if !reflect.DeepEqual(row["allowedActions"], []any{"update", "delete", "assignAccess"}) {
		t.Fatalf("allowed actions %v", row)
	}
	guarded := f.Do(t, "manager", "GET", "/role/1", "", 200).(map[string]any)
	if !reflect.DeepEqual(guarded["allowedActions"], []any{}) {
		t.Fatalf("protected role %v", guarded)
	}
	for _, body := range []string{`{"menuIds":null}`, `{"permissionIds":[2]}`, `{"menuIds":["0"]}`} {
		f.Do(t, "owner", "PUT", path+"/access", body, 400)
	}
	f.Do(t, "owner", "PUT", path+"/access", `{"permissionIds":["01","1"],"menuIds":["2"]}`, 200)
	grants := f.Do(t, "owner", "GET", path+"/access", "", 200).(map[string]any)
	if !reflect.DeepEqual(grants["menuIds"], []any{"1", "2"}) || !reflect.DeepEqual(grants["permissionIds"], []any{"1"}) {
		t.Fatalf("grants %v", grants)
	}
	f.Do(t, "owner", "DELETE", path, "", 200)
	f.Do(t, "owner", "GET", path, "", 404)
	var ok bool
	err := f.Pool.QueryRow(t.Context(), `SELECT count(*) FILTER (WHERE status=1)=4
		AND count(*) FILTER (WHERE status=0 AND result IS NULL AND error_msg='ForbiddenException')=4
		AND count(*) FILTER (WHERE status=0 AND result IS NULL AND error_msg='BadRequestException')=3
		AND count(*) FILTER (WHERE status=0 AND result IS NULL AND error_msg='BusinessException')=1
		AND count(*) FILTER (WHERE status=0 AND result IS NULL AND error_msg='Error')=1
		FROM operation_logs WHERE module='role' AND category='security'`).Scan(&ok)
	if err != nil || !ok {
		t.Fatalf("role audit classification %v, %v", ok, err)
	}
}
