package department

import (
	"testing"

	"go-web/server/internal/shared/adminform/admintest"
)

func TestDepartmentHTTPPostgres(t *testing.T) {
	f := admintest.New(t, New)
	const input = `{"name":"HQ","code":"hq","leader":"Owner","order":10,"email":"Info@Example.com"}`
	f.Do(t, "owner", "POST", "/department", `{"name":"A","code":"a","email":"bad"}`, 400)
	f.Do(t, "owner", "POST", "/department", `{"name":"A","code":"a","parentId":"999"}`, 400)
	root := f.Do(t, "owner", "POST", "/department", input, 201).(map[string]any)
	id := root["id"].(string)
	path := "/department/" + id
	f.Do(t, "owner", "POST", "/department", input, 409)
	f.Do(t, "owner", "PUT", path, `{"parentId":"`+id+`"}`, 400)
	child := f.Do(t, "owner", "POST", "/department", `{"name":"Child","code":"child","parentId":"`+id+`"}`, 201).(map[string]any)
	cid := child["id"].(string)
	f.Do(t, "owner", "PUT", path, `{"parentId":"`+cid+`"}`, 400)
	f.Do(t, "owner", "PUT", path, `{"code":"child"}`, 409)
	f.Do(t, "owner", "DELETE", path, "", 400)
	f.Do(t, "owner", "PUT", path, `{"code":"new-code","phone":"1234567","unrecognized":"ignored"}`, 200)
	got := f.Do(t, "owner", "GET", path, "", 200).(map[string]any)
	if got["code"] != "new-code" || got["email"] != "Info@Example.com" || got["leader"] != "Owner" || got["order"] != float64(10) {
		t.Fatalf("department %v", got)
	}
	roots := f.Do(t, "owner", "GET", "/department", "", 200).([]any)
	if len(roots) != 1 || roots[0].(map[string]any)["children"].([]any)[0].(map[string]any)["id"] != cid {
		t.Fatalf("department tree %v", roots)
	}
	rows := f.Do(t, "owner", "GET", "/department/list", "", 200).([]any)
	if len(rows) != 2 || rows[1].(map[string]any)["children"] != nil {
		t.Fatalf("flat list %v", rows)
	}
	f.Do(t, "owner", "PUT", "/department/"+cid, `{"parentId":null}`, 200)
	_, err := f.Pool.Exec(t.Context(), `UPDATE users SET dept_id=(SELECT id FROM departments WHERE code='new-code') WHERE id=3`)
	if err != nil {
		t.Fatal(err)
	}
	f.Do(t, "owner", "DELETE", path, "", 409)
	_, err = f.Pool.Exec(t.Context(), `UPDATE users SET dept_id=NULL WHERE id=3`)
	if err != nil {
		t.Fatal(err)
	}
	f.Do(t, "owner", "DELETE", path, "", 200)
	f.Do(t, "owner", "GET", path, "", 404)
	var ok bool
	err = f.Pool.QueryRow(t.Context(), `SELECT count(*)=1 AND bool_and(params::jsonb->'fields'='["code","phone"]'::jsonb AND params NOT LIKE '%1234567%')
		FROM operation_logs WHERE module='department' AND action='update' AND status=1 AND url='/department/'||$1::text`, id).Scan(&ok)
	if err != nil || !ok {
		t.Fatalf("department audit %v, %v", ok, err)
	}
	next := f.Do(t, "owner", "POST", "/department", input, 201).(map[string]any)
	f.OpposingMoves(t, "/department", next["id"].(string), cid)
}
