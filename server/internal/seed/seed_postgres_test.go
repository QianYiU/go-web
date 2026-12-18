package seed

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/password"
	"go-web/server/internal/testutil"
)

type testIDs struct{ last atomic.Int64 }

func (ids *testIDs) NextID() (int64, error) { return 1000 + ids.last.Add(1), nil }

func TestInitializePostgres(t *testing.T) {
	pool := testutil.NewPostgres(t)
	exec(t, pool, `INSERT INTO departments (id, name, code) VALUES (1, 'local headquarters', 'hq');
		INSERT INTO positions (id, name, code) VALUES (1, 'local leadership', 'ceo');
		INSERT INTO dict_types (id, name, code) VALUES (1, 'local gender', 'sys_user_gender');
		INSERT INTO dict_items (id, dict_type_id, label, value) VALUES (1, 1, 'local label', '1');
		INSERT INTO sys_configs (id, name, key, value) VALUES (1, 'local title', 'sys.app.name', 'Local App');`)
	ids := new(testIDs)
	seeder := New(store.New(pool), ids, password.WriteModeLegacy)
	settings := testSettings("development", nil)
	runInitialization(t, seeder, settings, true)
	wantCounts := map[string]int{
		"departments": 5, "positions": 9, "roles": 5, "permissions": 54, "menus": 24, "users": 4,
		"user_roles": 4, "user_positions": 4, "role_permissions": 121, "role_menus": 67, "dict_types": 7,
		"dict_items": 25, "sys_configs": 6, "notices": 2, "scheduled_tasks": 0,
	}
	assertCounts(t, pool, wantCounts)
	assertCount(t, pool, `SELECT count(*) FROM dict_items WHERE dict_type_id = 1 AND value = '1' AND label = 'local label'`, 1)
	assertCount(t, pool, `SELECT count(*) FROM sys_configs WHERE key = 'sys.app.name' AND value = 'Local App'`, 1)
	for _, account := range append([]account{{
		email: "superadmin@example.com", username: "super_admin", password: "SuperAdmin123!",
		role: "super_admin", department: "hq", position: "ceo",
	}}, demoAccounts...) {
		assertAccount(t, pool, account, "$2b$10$")
	}
	for _, grant := range initialCatalog.Grants {
		assertCount(t, pool, `SELECT count(*) FROM role_permissions rp JOIN roles r ON r.id = rp.role_id
			JOIN permissions p ON p.id = rp.permission_id WHERE r.code = $1 AND p.code = ANY($2::varchar[]) AND p.is_system`,
			len(grant.Permissions), grant.Role, grant.Permissions)
		assertCount(t, pool, `SELECT count(*) FROM role_menus rm JOIN roles r ON r.id = rm.role_id
			JOIN menus m ON m.id = rm.menu_id WHERE r.code = $1 AND m.code = ANY($2::varchar[])`,
			len(grant.Menus), grant.Role, grant.Menus)
	}
	assertCount(t, pool, `SELECT count(*) FROM sys_configs WHERE key = 'sys.account.registerEnabled' AND value = 'true' AND is_built_in`, 1)
	assertCount(t, pool, `SELECT count(*) FROM notices n JOIN users u ON n.created_by = u.id WHERE u.username IN ('admin', 'super_admin')`, 2)
	assertCount(t, pool, `SELECT count(*) FROM menus task JOIN menus catalogue ON task.parent_id = catalogue.id
		JOIN menus root ON catalogue.parent_id = root.id WHERE task.code = 'monitor:scheduled-task' AND root.code = 'management'`, 1)
	exec(t, pool, `UPDATE users SET password_hash = 'operator-hash' WHERE username = 'super_admin';
		UPDATE sys_configs SET value = 'false' WHERE key = 'sys.account.registerEnabled';
		UPDATE menus SET name = 'custom task menu' WHERE code = 'monitor:scheduled-task';`)
	before := ids.last.Load()
	runInitialization(t, seeder, testSettings("development", map[string]string{"SEED_SUPER_ADMIN_PASSWORD": "new-credentials"}), false)
	if ids.last.Load() != before {
		t.Error("duplicate seed allocated IDs")
	}
	assertCounts(t, pool, wantCounts)
	assertCount(t, pool, `SELECT count(*) FROM users WHERE username = 'super_admin' AND password_hash = 'operator-hash'`, 1)
	assertCount(t, pool, `SELECT count(*) FROM sys_configs WHERE key = 'sys.account.registerEnabled' AND value = 'false'`, 1)
	assertCount(t, pool, `SELECT count(*) FROM menus WHERE code = 'monitor:scheduled-task' AND name = 'custom task menu'`, 1)
}

func TestInitializeProductionPostgres(t *testing.T) {
	pool := testutil.NewPostgres(t)
	ids := new(testIDs)
	seeder := New(store.New(pool), ids, password.WriteModeScryptV1)
	settings := testSettings("production", nil)
	if _, err := seeder.Initialize(t.Context(), settings); err == nil || !strings.Contains(err.Error(), "SEED_SUPER_ADMIN_EMAIL") {
		t.Fatal("empty production requires administrator credentials")
	}
	assertCounts(t, pool, map[string]int{"users": 0, "roles": 0, "permissions": 0, "menus": 0})
	if ids.last.Load() != 0 {
		t.Fatal("invalid production settings consumed IDs")
	}
	const secret = "SeedOwner-Postgres-6139"
	settings = testSettings("production", map[string]string{
		"SEED_SUPER_ADMIN_EMAIL": " Named.Owner@Example.com ", "SEED_SUPER_ADMIN_USERNAME": "site-owner", "SEED_SUPER_ADMIN_PASSWORD": secret,
	})
	runInitialization(t, seeder, settings, true)
	assertAccount(t, pool, account{
		email: "named.owner@example.com", username: "site-owner", password: secret,
		role: "super_admin", department: "hq", position: "ceo",
	}, "$scrypt$v1$")
	assertCounts(t, pool, map[string]int{"users": 1, "departments": 1, "positions": 1, "sys_configs": 6, "notices": 1, "scheduled_tasks": 0})
	assertCount(t, pool, `SELECT count(*) FROM sys_configs WHERE (key = 'sys.account.registerEnabled' AND value = 'false')
		OR (key = 'sys.user.defaultPassword' AND value = '')`, 2)
	runInitialization(t, seeder, testSettings("production", nil), false)
}

func TestInitializePartialPostgres(t *testing.T) {
	pool := testutil.NewPostgres(t)
	exec(t, pool, `INSERT INTO roles (id, name, code, system_key) VALUES
		(1, 'renamed canonical', 'site-owner-role', 'super_admin'), (2, 'administrator', 'admin', NULL),
		(3, 'inspect only', 'auditor', NULL), (4, 'custom', 'custom', NULL), (5, 'lookalike', 'super_admin', NULL);
		INSERT INTO users (id, email, username, password_hash) VALUES (1,'owner@example.com','owner','operator-hash');
		INSERT INTO user_roles VALUES (1,1);
		INSERT INTO permissions (id, name, code, status) VALUES
		(1, 'own upload name', 'file:upload', 1), (2, 'custom permission', 'custom:edit', 1),
		(3, 'own access name', 'role:assign-access', 0);
		INSERT INTO role_permissions (role_id, permission_id) VALUES (4,1), (4,2);
		INSERT INTO menus (id, name, code, type) VALUES (1, 'existing group', 'management', 0);
		INSERT INTO role_menus (role_id, menu_id) VALUES (4,1);`)
	ids := new(testIDs)
	seeder := New(store.New(pool), ids, password.WriteModeLegacy)
	settings := testSettings("production", nil)
	runInitialization(t, seeder, settings, false)
	assertCounts(t, pool, map[string]int{
		"users": 1, "roles": 5, "menus": 3, "permissions": 13, "role_permissions": 27, "role_menus": 10,
		"departments": 0, "dict_types": 0, "sys_configs": 0, "notices": 0,
	})
	assertCount(t, pool, `SELECT count(*) FROM users WHERE username = 'owner' AND password_hash = 'operator-hash'`, 1)
	assertCount(t, pool, `SELECT count(*) FROM permissions WHERE id = 3 AND name = 'own access name' AND status = 0 AND is_system`, 1)
	assertCount(t, pool, `SELECT count(*) FROM permissions WHERE id = 2 AND NOT is_system`, 1)
	assertCount(t, pool, `SELECT count(*) FROM roles WHERE id = 1 AND system_key = 'super_admin'`, 1)
	assertCount(t, pool, `SELECT count(*) FROM roles WHERE id = 5 AND system_key IS NULL`, 1)
	assertCount(t, pool, `SELECT count(*) FROM role_permissions WHERE role_id = 5`, 0)
	assertCount(t, pool, `SELECT count(*) FROM role_permissions rp JOIN permissions p ON p.id = rp.permission_id
		WHERE rp.role_id = 4 AND p.code IN ('file:upload','file:view','custom:edit')`, 3)
	assertCount(t, pool, `SELECT count(*) FROM role_permissions rp JOIN permissions p ON p.id = rp.permission_id
		WHERE rp.role_id = 3 AND p.code IN ('scheduled-task:view','scheduled-task-run:view')`, 2)
	assertCount(t, pool, `SELECT count(*) FROM role_permissions rp JOIN permissions p ON p.id = rp.permission_id
		WHERE rp.role_id IN (1,2) AND p.code = 'file:manage-all'`, 2)
	assertCount(t, pool, `SELECT count(*) FROM menus task JOIN menus catalogue ON task.parent_id = catalogue.id
		JOIN menus root ON catalogue.parent_id = root.id WHERE task.code = 'monitor:scheduled-task' AND root.id = 1`, 1)
	before := ids.last.Load()
	runInitialization(t, seeder, settings, false)
	if ids.last.Load() != before {
		t.Error("repeated partial-data synchronization allocated new IDs")
	}
}

func TestInitializeRoleOnlyPostgres(t *testing.T) {
	pool := testutil.NewPostgres(t)
	exec(t, pool, `INSERT INTO roles (id, name, code) VALUES (1, 'system administrator', 'super_admin')`)
	seeder := New(store.New(pool), new(testIDs), password.WriteModeLegacy)
	runInitialization(t, seeder, testSettings("development", nil), false)
	assertCounts(t, pool, map[string]int{"roles": 1, "menus": 3, "permissions": 11, "users": 0})
	assertCount(t, pool, `SELECT count(*) FROM roles WHERE id = 1 AND system_key = 'super_admin'`, 1)
	assertCount(t, pool, `SELECT count(*) FROM menus m JOIN menus p ON m.parent_id = p.id WHERE m.code = 'monitor:cat' AND p.code = 'monitor'`, 1)
}

func TestInitializePreservesRevocationsPostgres(t *testing.T) {
	pool := testutil.NewPostgres(t)
	seeder := New(store.New(pool), new(testIDs), password.WriteModeLegacy)
	settings := testSettings("development", map[string]string{"SEED_CREATE_DEMO_USERS": "false"})
	runInitialization(t, seeder, settings, true)
	const revoked = ` FROM role_permissions rp JOIN permissions p ON p.id = rp.permission_id JOIN roles r ON r.id = rp.role_id
		WHERE (r.code='admin' AND p.code IN ('file:manage-all','user:reset-password','file:view'))
		OR (r.code='auditor' AND p.code='scheduled-task:view')`
	const menu = ` FROM role_menus rm JOIN menus m ON m.id=rm.menu_id JOIN roles r ON r.id=rm.role_id
		WHERE r.code='auditor' AND m.code='monitor:scheduled-task'`
	assertCount(t, pool, "SELECT count(*)"+revoked, 4)
	assertCount(t, pool, "SELECT count(*)"+menu, 1)
	exec(t, pool, "DELETE FROM role_permissions WHERE (role_id, permission_id) IN (SELECT rp.role_id, rp.permission_id"+revoked+")")
	exec(t, pool, "DELETE FROM role_menus WHERE (role_id, menu_id) IN (SELECT rm.role_id, rm.menu_id"+menu+")")
	runInitialization(t, seeder, testSettings("production", map[string]string{"SEED_SUPER_ADMIN_USERNAME": "ignored.value"}), false)
	assertCount(t, pool, "SELECT count(*)"+revoked, 0)
	assertCount(t, pool, "SELECT count(*)"+menu, 0)
}

func TestInitializeConcurrentPostgres(t *testing.T) {
	pool := testutil.NewPostgres(t)
	seeder := New(store.New(pool), new(testIDs), password.WriteModeLegacy)
	settings := testSettings("development", map[string]string{"SEED_CREATE_DEMO_USERS": "false"})
	type completion struct {
		result Result
		err    error
	}
	start := make(chan struct{})
	done := make(chan completion, 2)
	for range 2 {
		go func() {
			<-start
			result, err := seeder.Initialize(t.Context(), settings)
			done <- completion{result, err}
		}()
	}
	close(start)
	initialized := 0
	for range 2 {
		got := <-done
		if got.err != nil {
			t.Fatal(got.err)
		}
		if got.result.Initialized {
			initialized++
		}
	}
	if initialized != 1 {
		t.Fatalf("expected one initializer, got %d", initialized)
	}
	assertCounts(t, pool, map[string]int{"users": 1, "roles": 5, "menus": 24, "permissions": 54})
}

func TestInitializeFailurePostgres(t *testing.T) {
	pool := testutil.NewPostgres(t)
	exec(t, pool, `CREATE FUNCTION fail_notices() RETURNS trigger AS $$
		BEGIN
			RAISE EXCEPTION 'private hash %', (SELECT password_hash FROM users LIMIT 1);
		END;
		$$ LANGUAGE plpgsql;
		CREATE TRIGGER fail_notice BEFORE INSERT ON notices FOR EACH ROW EXECUTE FUNCTION fail_notices();`)
	seeder := New(store.New(pool), new(testIDs), password.WriteModeLegacy)
	settings := testSettings("development", map[string]string{"SEED_CREATE_DEMO_USERS": "false"})
	result, err := seeder.Initialize(t.Context(), settings)
	if result.Initialized || err == nil || !strings.Contains(err.Error(), "P0001") || strings.Contains(err.Error(), "private hash") {
		t.Fatal("expected a safe error with the PostgreSQL SQLSTATE and no inserted values")
	}
	assertCounts(t, pool, map[string]int{
		"departments": 0, "positions": 0, "roles": 0, "menus": 0, "users": 0, "permissions": 0,
		"dict_types": 0, "dict_items": 0, "sys_configs": 0, "notices": 0, "role_permissions": 0,
	})
	exec(t, pool, `DROP TRIGGER fail_notice ON notices`)
	runInitialization(t, seeder, settings, true)
}

func TestInitializeCanceledPostgres(t *testing.T) {
	pool := testutil.NewPostgres(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ids := new(testIDs)
	seeder := New(store.New(pool), nextIDFunc(func() (int64, error) {
		id, err := ids.NextID()
		if ids.last.Load() == 3 {
			cancel()
		}
		return id, err
	}), password.WriteModeLegacy)
	result, err := seeder.Initialize(ctx, testSettings("development", nil))
	if result.Initialized || !errors.Is(err, context.Canceled) {
		t.Fatalf("interrupted initialization returned %+v, %v", result, err)
	}
	assertCounts(t, pool, map[string]int{"departments": 0, "users": 0, "roles": 0})
}

type nextIDFunc func() (int64, error)

func (f nextIDFunc) NextID() (int64, error) { return f() }

func runInitialization(t *testing.T, seeder *Seeder, settings Settings, want bool) {
	t.Helper()
	result, err := seeder.Initialize(t.Context(), settings)
	if err != nil || result.Initialized != want {
		t.Fatalf("Initialize() = %+v, %v; want initialized=%v", result, err, want)
	}
}

func exec(t *testing.T, pool *pgxpool.Pool, sql string) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql); err != nil {
		t.Fatal(err)
	}
}

func assertAccount(t *testing.T, pool *pgxpool.Pool, account account, hashPrefix string) {
	t.Helper()
	var email, hash, roleCode, department, position string
	err := pool.QueryRow(t.Context(), `SELECT u.email, u.password_hash, r.code, d.code, p.code FROM users u
		JOIN departments d ON d.id=u.dept_id JOIN user_roles ur ON ur.user_id=u.id JOIN roles r ON r.id=ur.role_id
		JOIN user_positions up ON up.user_id=u.id JOIN positions p ON p.id=up.position_id WHERE u.username=$1`, account.username).
		Scan(&email, &hash, &roleCode, &department, &position)
	if err != nil || email != account.email || roleCode != account.role || department != account.department || position != account.position {
		t.Fatalf("account associations mismatch for %q: %v", account.username, err)
	}
	verified, err := password.NewHasher(password.WriteModeLegacy).Verify(t.Context(), account.password, hash)
	if err != nil || !verified || !strings.HasPrefix(hash, hashPrefix) {
		t.Fatalf("stored credential does not verify for %q", account.username)
	}
}

func assertCounts(t *testing.T, pool *pgxpool.Pool, want map[string]int) {
	t.Helper()
	for table, count := range want {
		assertCount(t, pool, fmt.Sprintf("SELECT count(*) FROM %s", table), count)
	}
}

func assertCount(t *testing.T, pool *pgxpool.Pool, query string, want int, args ...any) {
	t.Helper()
	var count int
	if err := pool.QueryRow(t.Context(), query, args...).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != want {
		t.Errorf("%s returned %d rows, want %d", query, count, want)
	}
}
