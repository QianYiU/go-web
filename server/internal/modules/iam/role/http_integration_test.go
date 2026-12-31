package role

import (
	"encoding/json"
	"reflect"
	"strconv"
	"testing"

	"go-web/server/internal/api"
	"go-web/server/internal/modules/audit"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/adminform/admintest"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/security"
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

type roleAndAuditRoutes struct {
	role *Service
	log  *audit.Service
}

func (r roleAndAuditRoutes) Register(routes *api.Routes) {
	r.role.Register(routes)
	r.log.Register(routes)
}

func TestLargeRoleAssignmentAuditPostgres(t *testing.T) {
	f := admintest.New(t, func(s *store.Store, policy *security.Policy, ids auditwrite.IDSource) roleAndAuditRoutes {
		return roleAndAuditRoutes{New(s, policy, ids), audit.New(s, policy, ids)}
	})
	ctx := t.Context()
	if _, err := f.Pool.Exec(ctx, `
		INSERT INTO roles (id,name,code) VALUES (3,'target','target');
		INSERT INTO permissions(id,name,code) VALUES (1000,'log view','operation-log:view');
		INSERT INTO role_permissions(role_id,permission_id) VALUES (1,1000);
		INSERT INTO permissions(id,name,code)
		SELECT 1000000000000000000 + n, 'permission', 'test:' || n FROM generate_series(1,100) n;
		INSERT INTO menus(id,parent_id,name,code,type) VALUES
		(2000000000000000001,NULL,'parent','parent',0),
		(2000000000000000002,2000000000000000001,'folder','folder',1),
		(2000000000000000003,2000000000000000002,'child','child',2);
		INSERT INTO menus(id,parent_id,name,code,type)
		SELECT 2000000000000000000 + n, 2000000000000000002, 'child', 'child:' || n, 2 FROM generate_series(4,103) n
	`); err != nil {
		t.Fatal(err)
	}
	permissionIDs := make([]string, 100)
	for i := range permissionIDs {
		permissionIDs[i] = strconv.FormatInt(1_000_000_000_000_000_001+int64(i), 10)
	}
	menuIDs := make([]string, 103)
	for i := range menuIDs {
		menuIDs[i] = strconv.FormatInt(2_000_000_000_000_000_001+int64(i), 10)
	}
	body, err := json.Marshal(map[string][]string{"permissionIds": permissionIDs, "menuIds": menuIDs[2:]})
	if err != nil {
		t.Fatal(err)
	}
	f.Do(t, "owner", "PUT", "/role/3/access", string(body), 200)

	var stored string
	var grantedPermissions, grantedMenus []string
	if err := f.Pool.QueryRow(ctx, `
		SELECT params,
		       ARRAY(SELECT permission_id::text FROM role_permissions WHERE role_id=3 ORDER BY permission_id),
		       ARRAY(SELECT menu_id::text FROM role_menus WHERE role_id=3 ORDER BY menu_id)
		FROM operation_logs WHERE module='role' AND action='assign-access' AND category='security' AND status=1
	`).Scan(&stored, &grantedPermissions, &grantedMenus); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(grantedPermissions, permissionIDs) || !reflect.DeepEqual(grantedMenus, menuIDs) {
		t.Fatalf("unexpected database grants: %v, %v", grantedPermissions, grantedMenus)
	}
	check := func(origin, params string) {
		t.Helper()
		var detail struct {
			TargetID               string
			PermissionIDs, MenuIDs []string
		}
		if err := json.Unmarshal([]byte(params), &detail); err != nil {
			t.Fatalf("%s security audit is invalid JSON (%d bytes): %v", origin, len(params), err)
		}
		if detail.TargetID != "3" || !reflect.DeepEqual(detail.PermissionIDs, permissionIDs) || !reflect.DeepEqual(detail.MenuIDs, menuIDs) {
			t.Fatalf("%s security audit differs from grants: %+v", origin, detail)
		}
	}
	check("database", stored)
	page := f.Do(t, "owner", "GET", "/operation-log?keyword=role", "", 200).(map[string]any)
	logs := page["list"].([]any)
	if len(logs) != 1 {
		t.Fatalf("unexpected audit API results: %v", logs)
	}
	check("log API", logs[0].(map[string]any)["params"].(string))
}
