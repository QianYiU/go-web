package accessview

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"

	"go-web/server/internal/db"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/seed"
	"go-web/server/internal/shared/password"
	"go-web/server/internal/testutil"
)

type testIDs int64

func (ids *testIDs) NextID() (int64, error) {
	*ids++
	return int64(*ids), nil
}

func TestSeededAccessPostgres(t *testing.T) {
	pool := testutil.NewPostgres(t)
	ctx := t.Context()
	s := store.New(pool)
	ids := testIDs(100000000000000000)
	t.Setenv("SEED_SUPER_ADMIN_EMAIL", "access@example.com")
	t.Setenv("SEED_SUPER_ADMIN_USERNAME", "access-admin")
	t.Setenv("SEED_SUPER_ADMIN_PASSWORD", "AccessFixture-2026")
	t.Setenv("SEED_CREATE_DEMO_USERS", "false")
	result, err := seed.New(s, &ids, password.WriteModeLegacy).Initialize(ctx, seed.LoadSettings("production"))
	if err != nil || !result.Initialized {
		t.Fatal(result, err)
	}
	var uid int64
	if err := pool.QueryRow(ctx, "SELECT id FROM users WHERE username = 'access-admin'").Scan(&uid); err != nil {
		t.Fatal(err)
	}
	read := func() Relations {
		t.Helper()
		var grants Relations
		err := s.WithTxOptions(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(q *db.Queries) error {
			var err error
			grants, err = Load(ctx, q, uid)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		menu, err := UserMenu(ctx, s.Queries(), uid)
		if err != nil || !reflect.DeepEqual(menu, grants.Menu) {
			t.Fatalf("menu differs from profile: %v", err)
		}
		return grants
	}
	update := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	g := read()
	if len(g.Roles) != 1 || g.Roles[0].Code != "super_admin" || len(g.Permissions) != 54 ||
		len(g.Menu) != 2 || g.Menu[0].Code != "dashboard" || g.Menu[1].Code != "management" {
		t.Fatalf("unexpected seeded access: %+v", g)
	}
	menus := indexMenu(t, g.Menu)
	detail := menus["management:system:user:detail"]
	if len(menus) != 24 || detail == nil || !detail.Hidden || detail.Component == nil ||
		*detail.Component != "/pages/management/system/user/detail" || !reflect.DeepEqual(detail.Auth, []string{"user:view"}) {
		t.Fatalf("seeded hidden route missing or malformed: %+v", detail)
	}
	update(`INSERT INTO user_roles (user_id, role_id) SELECT u.id, r.id FROM users u, roles r WHERE r.code='admin';
		UPDATE permissions SET status=0 WHERE code='user:view';
		UPDATE menus SET status=0 WHERE code IN ('dashboard', 'monitor:scheduled-task');
		UPDATE menus SET disabled=true WHERE code='management:system:user:detail';`)
	g = read()
	menus = indexMenu(t, g.Menu)
	if len(g.Roles) != 2 || len(g.Permissions) != 53 || len(menus) != 20 || menus["dashboard"] != nil ||
		menus["workbench"] != nil || menus["monitor:scheduled-task"] != nil {
		t.Fatalf("disabled or duplicate grants: %+v", g)
	}
	for _, p := range g.Permissions {
		if p.Code == "user:view" || p.Status != 1 {
			t.Fatalf("inactive permission: %+v", p)
		}
	}
	if m := menus["management:system:user:detail"]; m == nil || !m.Hidden || !m.Disabled {
		t.Fatal("navigation flags filtered an active route")
	}
	update("UPDATE roles SET status=0 WHERE code='super_admin'")
	g = read()
	if len(g.Roles) != 1 || g.Roles[0].Code != "admin" || len(g.Permissions) == 0 || len(g.Permissions) >= 53 {
		t.Fatalf("disabled role grants retained: %+v", g)
	}
	update("UPDATE roles SET status=0 WHERE code='admin'")
	for _, sql := range []string{"", "DELETE FROM user_roles"} {
		if sql != "" {
			update(sql)
		}
		raw, err := json.Marshal(read())
		if err != nil || string(raw) != `{"roles":[],"permissions":[],"menu":[]}` {
			t.Fatalf("empty access: %s, %v", raw, err)
		}
	}
}

func indexMenu(t *testing.T, roots []*Menu) map[string]*Menu {
	t.Helper()
	out := make(map[string]*Menu)
	for len(roots) > 0 {
		node := roots[0]
		if out[node.Code] != nil {
			t.Fatalf("duplicate route %q", node.Code)
		}
		out[node.Code] = node
		roots = append(roots[1:], node.Children...)
	}
	return out
}
