package role

import (
	"errors"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/shared/security"
	"go-web/server/internal/testutil"
)

type testIDs struct{ atomic.Int64 }

func (ids *testIDs) NextID() (int64, error) { return ids.Add(1), nil }

func fixture(t *testing.T) (*pgxpool.Pool, *Service, security.Actor, security.Actor) {
	t.Helper()
	pool := testutil.NewPostgres(t)
	_, err := pool.Exec(t.Context(), `
		INSERT INTO users(id,email,username,password_hash) VALUES
			(1,'manager@example.com','manager','test'),(2,'owner@example.com','owner','test');
		INSERT INTO auth_sessions(id,user_id,expires_at,expiration_mode) VALUES
			('00000000-0000-4000-8000-000000000001',1,now()+interval '1 day','fixed'),
			('00000000-0000-4000-8000-000000000002',2,now()+interval '1 day','fixed');
		INSERT INTO roles(id,name,code,system_key) VALUES
			(1,'manager','manager',NULL),(2,'owner','owner','super_admin'),(3,'target','target',NULL);
		INSERT INTO user_roles(user_id,role_id) VALUES (1,1),(2,2);
		INSERT INTO permissions(id,name,code,status) VALUES
			(1,'view','role:view',1),(2,'assign','role:assign-access',1),
			(3,'other','other:view',1),(4,'inactive','inactive:view',0);
		INSERT INTO role_permissions(role_id,permission_id) VALUES
			(1,1),(1,2),(1,4),(2,1),(2,2),(3,1);
		INSERT INTO menus(id,parent_id,name,code,type,status) VALUES
			(1,NULL,'root','root',0,1),(2,1,'folder','folder',1,1),(3,2,'leaf','leaf',2,1),
			(4,NULL,'inactive','inactive',1,0),(5,4,'isolated','isolated',2,1);
		INSERT INTO role_menus(role_id,menu_id) VALUES (1,1),(1,2),(1,3),(1,4),(1,5),(3,4);
	`)
	if err != nil {
		t.Fatal(err)
	}
	s := store.New(pool)
	ids := &testIDs{}
	service := New(s, security.New(s, auditwrite.New(s, ids)), ids)
	return pool, service,
		security.Actor{ID: 1, SessionID: "00000000-0000-4000-8000-000000000001"},
		security.Actor{ID: 2, SessionID: "00000000-0000-4000-8000-000000000002"}
}

func wantStatus(t *testing.T, err error, code int) {
	t.Helper()
	var apiErr *httpx.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != code {
		t.Fatalf("want status %d, got %v", code, err)
	}
}

func TestAccessPostgres(t *testing.T) {
	pool, service, manager, owner := fixture(t)
	ctx := t.Context()
	want := Access{
		PermissionIDs: []string{"1"}, MenuIDs: []string{"4"},
		AssignablePermissionIDs: []string{"1", "2"}, AssignableMenuIDs: []string{"1", "2", "3", "5"},
	}
	got, err := service.GetAccess(ctx, manager, 3)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("initial grants %+v, %v", got, err)
	}
	got, err = service.UpdateAccess(ctx, manager, 3, Assignments{PermissionIDs: []int64{2, 2}, MenuIDs: []int64{3, 3}})
	want.PermissionIDs, want.MenuIDs = []string{"2"}, []string{"1", "2", "3"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("replaced grants %+v, %v", got, err)
	}
	var audited bool
	err = pool.QueryRow(ctx, `SELECT count(*)=1 AND bool_and(category='security' AND user_id=1
		AND module='role' AND action='assign-access' AND url='/role/3'
		AND params::jsonb='{"targetId":"3","permissionIds":["2"],"menuIds":["1","2","3"]}'::jsonb)
		FROM operation_logs`).Scan(&audited)
	if err != nil || !audited {
		t.Fatalf("audit %t, %v", audited, err)
	}
	want.AssignablePermissionIDs, want.AssignableMenuIDs = []string{"1", "2", "3", "4"}, []string{"1", "2", "3", "4", "5"}
	got, err = service.GetAccess(ctx, owner, 3)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("administrator read %+v, %v", got, err)
	}
	got, err = service.UpdateAccess(ctx, owner, 3, Assignments{})
	want.PermissionIDs, want.MenuIDs = []string{}, []string{}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("cleared grants %+v, %v", got, err)
	}
}

func TestAccessRejectedPostgres(t *testing.T) {
	pool, service, manager, owner := fixture(t)
	ctx := t.Context()
	before, err := service.GetAccess(ctx, owner, 3)
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.GetAccess(ctx, manager, 99)
	wantStatus(t, err, 404)
	for _, tc := range []struct {
		name   string
		actor  security.Actor
		id     int64
		grants Assignments
		status int
	}{
		{"missing role", owner, 99, Assignments{}, 404},
		{"protected target", manager, 2, Assignments{}, 403},
		{"out of scope permission", manager, 3, Assignments{PermissionIDs: []int64{3}}, 403},
		{"disabled ancestor", manager, 3, Assignments{MenuIDs: []int64{5}}, 403},
		{"unknown ID outside scope", manager, 3, Assignments{MenuIDs: []int64{99}}, 403},
		{"unknown permission", owner, 3, Assignments{PermissionIDs: []int64{2, 99}, MenuIDs: []int64{3}}, 400},
		{"unknown menu", owner, 3, Assignments{PermissionIDs: []int64{2}, MenuIDs: []int64{3, 99}}, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := service.UpdateAccess(ctx, tc.actor, tc.id, tc.grants)
			wantStatus(t, err, tc.status)
		})
	}
	after, err := service.GetAccess(ctx, owner, 3)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("rejected update changed grants %+v, %v", after, err)
	}
	var count int
	if err = pool.QueryRow(ctx, "SELECT count(*) FROM operation_logs").Scan(&count); err != nil || count != 0 {
		t.Fatalf("unexpected success audits %d, %v", count, err)
	}
	if _, err = pool.Exec(ctx, "DELETE FROM role_permissions WHERE role_id=2"); err != nil {
		t.Fatal(err)
	}
	owner.Permissions = []string{"role:view", "role:assign-access"}
	_, err = service.GetAccess(ctx, owner, 3)
	wantStatus(t, err, 403)
	_, err = service.UpdateAccess(ctx, owner, 3, Assignments{})
	wantStatus(t, err, 403)
}

func TestAccessAuditRollbackPostgres(t *testing.T) {
	pool, service, manager, _ := fixture(t)
	ctx := t.Context()
	before, err := service.GetAccess(ctx, manager, 3)
	if err != nil {
		t.Fatal(err)
	}
	// Force the mandatory audit INSERT to fail after both sets are replaced.
	if _, err = pool.Exec(ctx, `ALTER TABLE operation_logs ADD CONSTRAINT reject_assignment CHECK (action <> 'assign-access')`); err != nil {
		t.Fatal(err)
	}
	got, err := service.UpdateAccess(ctx, manager, 3, Assignments{PermissionIDs: []int64{2}, MenuIDs: []int64{3}})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.ConstraintName != "reject_assignment" || !reflect.DeepEqual(got, Access{}) {
		t.Fatalf("failed transaction returned %+v, %v", got, err)
	}
	after, err := service.GetAccess(ctx, manager, 3)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("audit failure changed grants %+v, %v", after, err)
	}
}
