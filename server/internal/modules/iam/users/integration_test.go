package users

import (
	"reflect"
	"testing"

	"go-web/server/internal/modules/iam/account"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/adminform/admintest"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/password"
	"go-web/server/internal/shared/security"
)

func TestUserScopeAndAuditRollbackPostgres(t *testing.T) {
	f := admintest.New(t, func(st *store.Store, policy *security.Policy, ids auditwrite.IDSource) *Service {
		accounts := account.New(st, ids, password.NewHasher(password.WriteModeLegacy), auditwrite.New(st, ids))
		return New(st, policy, accounts)
	})
	exec := func(sql string) {
		t.Helper()
		if _, err := f.Pool.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`
		INSERT INTO permissions (id, name, code) VALUES
			(201,'view','user:view'),(202,'create','user:create'),(203,'update','user:update'),
			(204,'delete','user:delete'),(205,'reset','user:reset-password'),(206,'unassigned','custom:unassigned');
		INSERT INTO role_permissions(role_id,permission_id)
			SELECT r.id,p.id FROM roles r CROSS JOIN permissions p WHERE p.id BETWEEN 201 AND 205;
		INSERT INTO roles(id,name,code,status) VALUES(3,'Unassigned','unassigned',0);
		INSERT INTO role_permissions(role_id,permission_id) VALUES(3,206);
		INSERT INTO users(id,email,username,password_hash) VALUES(4,'limited@example.com','limited','test');
		INSERT INTO user_roles(user_id,role_id) VALUES(4,3);
		INSERT INTO departments(id,name,code) VALUES (1,'Local','local');
	`)
	for _, id := range []string{"1", "4"} {
		path := "/users/" + id
		view := f.Do(t, "manager", "GET", path, "", 200).(map[string]any)
		if !reflect.DeepEqual(view["allowedActions"], []any{}) {
			t.Fatalf("out-of-scope user exposes actions: %v", view)
		}
		f.Do(t, "manager", "PUT", path, `{"status":"0"}`, 403)
		f.Do(t, "manager", "PUT", path+"/password", `{"password":"Scope2-Managed"}`, 403)
		f.Do(t, "manager", "DELETE", path, "", 403)
	}
	// Disabling or deleting oneself is always forbidden, even with another
	// active super administrator available.
	exec(`INSERT INTO users(id,email,username,password_hash) VALUES(5,'owner2@example.com','owner2','test');
		INSERT INTO user_roles(user_id,role_id) VALUES(5,1);`)
	self := f.Do(t, "owner", "GET", "/users/1", "", 200).(map[string]any)
	if actions := self["allowedActions"].([]any); !reflect.DeepEqual(actions, []any{"update"}) {
		t.Fatalf("self actions should not offer delete: %v", actions)
	}
	f.Do(t, "owner", "PUT", "/users/1", `{"status":0}`, 403)
	f.Do(t, "owner", "DELETE", "/users/1", "", 403)
	f.Do(t, "manager", "PUT", "/users/2", `{"status":0}`, 403)
	f.Do(t, "manager", "DELETE", "/users/2", "", 403)
	mustSelf := func(query string) {
		t.Helper()
		var ok bool
		if err := f.Pool.QueryRow(t.Context(), query).Scan(&ok); err != nil || !ok {
			t.Fatalf("self-protection state differs from expected: %v", err)
		}
	}
	mustSelf(`SELECT (SELECT status=1 FROM users WHERE id=1) AND (SELECT status=1 FROM users WHERE id=2)
		AND (SELECT count(*)>=2 FROM users u JOIN user_roles ur ON ur.user_id=u.id JOIN roles r ON r.id=ur.role_id
		     WHERE r.system_key='super_admin' AND u.status=1)`)
	f.Do(t, "manager", "PUT", "/users/3", `{"password":"NoDirectWrite89"}`, 400)
	f.Do(t, "manager", "PUT", "/users/3", `{"nickname":"Reader","deptId":"0001","gender":"2"}`, 200)
	f.Do(t, "manager", "PUT", "/users/3", `{"nickname":"","deptId":"999"}`, 400)
	row := f.Do(t, "manager", "PUT", "/users/3", `{"phone":"","deptId":null,"gender":0}`, 200).(map[string]any)
	if row["nickname"] != "Reader" || row["deptId"] != nil || row["gender"] != float64(0) {
		t.Fatalf("unexpected partial update result: %v", row)
	}
	exec(`ALTER TABLE operation_logs ADD CONSTRAINT block_user_update CHECK (NOT (action='update' AND status=1 AND module='users')) NOT VALID;`)
	f.Do(t, "manager", "PUT", "/users/3", `{"status":0}`, 500)
	must := func(query string) {
		t.Helper()
		var ok bool
		if err := f.Pool.QueryRow(t.Context(), query).Scan(&ok); err != nil || !ok {
			t.Fatalf("user state or audit differs from expected: %v", err)
		}
	}
	must(`SELECT u.status=1 AND s.revoked_at IS NULL FROM users u JOIN auth_sessions s ON s.user_id=u.id WHERE u.id=3`)
	exec(`ALTER TABLE operation_logs DROP CONSTRAINT block_user_update;`)
	f.Do(t, "manager", "PUT", "/users/3", `{"status":0}`, 200)
	must(`SELECT u.status=0 AND s.revoked_reason='user-disabled' FROM users u JOIN auth_sessions s ON s.user_id=u.id WHERE u.id=3`)
}
