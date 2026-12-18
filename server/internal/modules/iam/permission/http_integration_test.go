package permission

import (
	"testing"

	"go-web/server/internal/shared/adminform/admintest"
)

func TestPermissionHTTPPostgres(t *testing.T) {
	f := admintest.New(t, New)
	const input = `{"name":"Root","code":"root","type":"3","isSystem":true,"status":0}`
	f.Do(t, "manager", "POST", "/permission", input, 403)
	f.Do(t, "manager", "PUT", "/permission/1", `{"name":"Changed"}`, 403)
	f.Do(t, "manager", "DELETE", "/permission/1", "", 403)
	f.Do(t, "owner", "DELETE", "/permission/1", "", 400)
	f.Do(t, "owner", "POST", "/permission", `{"name":"A","code":"a","type":4}`, 400)
	f.Do(t, "owner", "POST", "/permission", `{"name":"A","code":"a","parentId":"999"}`, 400)
	root := f.Do(t, "owner", "POST", "/permission", input, 201).(map[string]any)
	id := root["id"].(string)
	path := "/permission/" + id
	if _, ok := root["isSystem"]; ok {
		t.Fatalf("unexpected internal field %v", root)
	}
	f.Do(t, "owner", "POST", "/permission", input, 409)
	f.Do(t, "owner", "PUT", path, `{"code":"changed"}`, 400)
	f.Do(t, "owner", "PUT", path, `{"parentId":"`+id+`"}`, 400)
	child := f.Do(t, "owner", "POST", "/permission", `{"name":"Child","code":"child","parentId":"`+id+`"}`, 201).(map[string]any)
	cid := child["id"].(string)
	f.Do(t, "owner", "PUT", path, `{"parentId":"`+cid+`"}`, 400)
	f.Do(t, "owner", "DELETE", path, "", 400)
	f.Do(t, "owner", "PUT", path, `{"name":"New"}`, 200)
	got := f.Do(t, "manager", "GET", path, "", 200).(map[string]any)
	if got["status"] != float64(0) || got["type"] != float64(3) || got["name"] != "New" {
		t.Fatalf("partial update %v", got)
	}
	if len(f.Do(t, "owner", "GET", "/permission", "", 200).([]any)) != 19 {
		t.Fatal("missing permissions")
	}
	f.Do(t, "owner", "PUT", "/permission/"+cid, `{"parentId":null}`, 200)
	f.Do(t, "owner", "DELETE", path, "", 200)
	f.Do(t, "owner", "GET", path, "", 404)
	f.OpposingMoves(t, "/permission", "1", cid)
}
