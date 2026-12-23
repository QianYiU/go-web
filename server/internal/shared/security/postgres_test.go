package security

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"go-web/server/internal/db"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/testutil"
)

const (
	managerSID = "00000000-0000-4000-8000-000000000001"
	targetSID  = "00000000-0000-4000-8000-000000000002"
	adminSID   = "00000000-0000-4000-8000-000000000003"
)

type testIDs struct{ atomic.Int64 }

func (ids *testIDs) NextID() (int64, error) { return ids.Add(1), nil }

func fixture(t *testing.T) (*pgxpool.Pool, *Policy, Actor) {
	t.Helper()
	pool := testutil.NewPostgres(t)
	_, err := pool.Exec(t.Context(), `
		INSERT INTO users(id,email,username,password_hash) VALUES
			(1,'manager@test','manager','hash'),(2,'target@test','target','hash'),(3,'admin@test','admin','hash'),(4,'other@test','other','hash');
		INSERT INTO auth_sessions(id,user_id,expires_at,expiration_mode) VALUES
			('00000000-0000-4000-8000-000000000001',1,now()+interval '1 day','fixed'),
			('00000000-0000-4000-8000-000000000002',2,now()+interval '1 day','fixed'),
			('00000000-0000-4000-8000-000000000003',3,now()+interval '1 day','fixed');
		INSERT INTO roles(id,name,code,system_key,status) VALUES (1,'manager','manager',NULL,1),
			(2,'target','target',NULL,1),(3,'system','custom-admin','super_admin',1),
			(4,'additional','additional',NULL,1),(5,'inactive','inactive',NULL,0);
		INSERT INTO user_roles(user_id,role_id) VALUES (1,1),(2,2),(3,3),(3,4),(4,5);
		INSERT INTO permissions(id,name,code,status) VALUES (1,'update','user:update',1),
			(2,'disabled','user:delete',0),(3,'run','scheduled-task:run',1),(4,'role','role:update',1),(5,'reset','user:reset-password',1);
		INSERT INTO role_permissions(role_id,permission_id) VALUES (1,1),(1,2),(1,3),(1,4),(2,1),(3,1),(3,5),(5,2);
		INSERT INTO menus(id,name,code,type,status) VALUES (1,'active','active',1,1),(2,'disabled','disabled',1,0);
		INSERT INTO role_menus(role_id,menu_id) VALUES (1,1),(1,2);
	`)
	if err != nil {
		t.Fatal(err)
	}
	s := store.New(pool)
	p := New(s, auditwrite.New(s, &testIDs{}))
	actor, err := p.Current(t.Context(), 1, managerSID)
	if err != nil {
		t.Fatal(err)
	}
	return pool, p, actor
}

func TestPostgresCurrent(t *testing.T) {
	pool, p, actor := fixture(t)
	ctx := t.Context()
	if actor.IsSuperAdmin || !slices.Equal(actor.Roles, []string{"manager"}) || !slices.Equal(actor.Permissions, []string{"role:update", "scheduled-task:run", "user:update"}) {
		t.Fatalf("actor %+v", actor)
	}
	for _, sid := range []string{"", targetSID, "malformed"} {
		_, err := p.Current(ctx, 1, sid)
		wantStatus(t, err, 401)
	}
	scope, err := p.Scope(ctx, actor)
	if err != nil || !slices.Equal(scope.MenuIDs, []int64{1}) || !slices.Equal(scope.PermissionIDs, []int64{1, 3, 4}) {
		t.Fatalf("grant scope %+v %v", scope, err)
	}
	users, err := p.ActionsForMany(ctx, actor, User, []int64{2, 3, 4})
	if err != nil || !slices.Equal(users[2], []string{"update"}) || len(users[3]) != 0 || len(users[4]) != 0 {
		t.Fatalf("user actions %v %v", users, err)
	}
	roles, err := p.ActionsForMany(ctx, actor, Role, []int64{2, 4, 5})
	if err != nil || !slices.Equal(roles[2], []string{"update"}) || len(roles[4]) != 0 || len(roles[5]) != 0 {
		t.Fatalf("role actions %v %v", roles, err)
	}
	for _, statement := range []string{
		"DELETE FROM role_permissions WHERE role_id=1 AND permission_id=1",
		"UPDATE roles SET status=0 WHERE id=1",
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
		current, err := p.Current(ctx, 1, managerSID)
		if err != nil {
			t.Fatal(err)
		}
		wantStatus(t, current.Require("user:update"), 403)
	}
	for _, statement := range []string{
		"UPDATE users SET status=0 WHERE id=1",
		"UPDATE users SET status=1 WHERE id=1; UPDATE auth_sessions SET expires_at=now() WHERE user_id=1",
		"UPDATE auth_sessions SET expires_at=now()+interval '1 day',revoked_at=now() WHERE user_id=1",
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
		_, err := p.Current(ctx, 1, managerSID)
		wantStatus(t, err, 401)
	}
}

func TestPostgresPolicyRun(t *testing.T) {
	pool, p, actor := fixture(t)
	ctx := t.Context()
	actor.Username = "stale"
	actor.IsSuperAdmin = true
	actor.Permissions = []string{"user:delete"}
	blocked := func(pgx.Tx, PolicyActor) (auditwrite.Event, error) {
		t.Fatal("unauthorized callback executed")
		return auditwrite.Event{}, nil
	}
	for _, tc := range []struct {
		permission string
		targets    Targets
		status     int
	}{
		{"user:delete", Targets{}, 403},
		{"user:update", Targets{UserIDs: []int64{3}}, 403},
		{"user:update", Targets{UserIDs: []int64{4}}, 403},
		{"user:update", Targets{UserIDs: []int64{99}}, 404},
		{"role:update", Targets{RoleIDs: []int64{4}}, 403},
		{"role:update", Targets{RoleIDs: []int64{5}}, 403},
		{"user:update", Targets{UserIDs: []int64{2}, SessionIDs: []string{adminSID}}, 401},
	} {
		wantStatus(t, p.Run(ctx, actor, tc.permission, tc.targets, blocked), tc.status)
	}
	targets := Targets{UserIDs: []int64{2, 2}, SessionIDs: []string{targetSID}, RevokeAll: true}
	update := func(name string) Mutation {
		return func(tx pgx.Tx, current PolicyActor) (auditwrite.Event, error) {
			if current.Username != "manager" || current.IsSuperAdmin || !slices.Equal(current.PermissionIDs, []int64{1, 3, 4}) || !slices.Equal(current.MenuIDs, []int64{1}) {
				t.Fatalf("stale actor %+v", current)
			}
			_, err := tx.Exec(ctx, "UPDATE users SET nickname=$1 WHERE id=2", name)
			return auditwrite.Event{Module: "users", Action: "update", TargetID: "2", Detail: map[string]any{"password": "hidden"}}, err
		}
	}
	if err := p.Run(ctx, actor, "user:update", targets, update("committed")); err != nil {
		t.Fatal(err)
	}
	// A second writer starting at the same ID forces a real audit INSERT error.
	s := store.New(pool)
	duplicate := New(s, auditwrite.New(s, &testIDs{}))
	if err := duplicate.Run(ctx, actor, "user:update", targets, update("rollback")); err == nil {
		t.Fatal("duplicate audit must fail")
	}
	var ok bool
	err := pool.QueryRow(ctx, `SELECT (SELECT nickname='committed' FROM users WHERE id=2)
		AND (SELECT count(*)=1 AND bool_and(username='manager' AND user_id=1 AND category='security'
		AND method='INTERNAL' AND url='/users/2' AND params::jsonb->>'password'='******') FROM operation_logs)`).Scan(&ok)
	if err != nil || !ok {
		t.Fatalf("atomic audit %v %v", ok, err)
	}
	admin, err := p.Current(ctx, 3, adminSID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO users(id,email,username,password_hash) VALUES(5,'admin2@test','admin2','hash');
		INSERT INTO user_roles(user_id,role_id) VALUES(5,3)`); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, p.Run(ctx, admin, "user:reset-password", Targets{UserIDs: []int64{3}}, blocked), 403)
	wantStatus(t, p.Run(ctx, admin, "user:update", Targets{UserIDs: []int64{3}, RevokeAll: true, ProhibitSelf: true}, blocked), 403)
	wantStatus(t, p.Run(ctx, admin, "user:delete", Targets{UserIDs: []int64{3}, RevokeAll: true, ProhibitSelf: true}, blocked), 403)
	err = p.Run(ctx, admin, "user:update", Targets{UserIDs: []int64{3}}, func(tx pgx.Tx, current PolicyActor) (auditwrite.Event, error) {
		if err := AssertCanDisableUser(ctx, tx, 3); err != nil {
			return auditwrite.Event{}, err
		}
		return auditwrite.Event{Module: "users", Action: "update", TargetID: "3"}, nil
	})
	if err != nil {
		t.Fatalf("another active administrator should remain disableable: %v", err)
	}
}

func TestPostgresQueuedActor(t *testing.T) {
	pool, _, _ := fixture(t)
	ctx := t.Context()
	check := func() error {
		return store.New(pool).WithTxScope(ctx, pgx.TxOptions{}, func(_ *db.Queries, tx pgx.Tx) error {
			_, err := RequireQueuedActor(ctx, tx, 1, "user:update")
			return err
		})
	}
	if err := check(); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM role_permissions WHERE role_id=1 AND permission_id=3"); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, check(), 403)
}

func TestPostgresPolicyWaiterRechecks(t *testing.T) {
	pool, p, actor := fixture(t)
	for _, tc := range []struct {
		name, change, restore string
		status                int
	}{
		{"permission", "DELETE FROM role_permissions WHERE role_id=1 AND permission_id=1", "INSERT INTO role_permissions(role_id,permission_id) VALUES(1,1)", 403},
		{"target", "INSERT INTO user_roles(user_id,role_id) VALUES(2,5)", "DELETE FROM user_roles WHERE user_id=2 AND role_id=5", 403},
		{"session", "UPDATE auth_sessions SET revoked_at=now() WHERE user_id=1", "UPDATE auth_sessions SET revoked_at=NULL WHERE user_id=1", 401},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			holder, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer holder.Rollback(context.Background())
			if err := db.New(holder).SecurityLockPolicy(ctx); err != nil {
				t.Fatal(err)
			}
			if _, err := holder.Exec(ctx, tc.change); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				done <- p.Run(ctx, actor, "user:update", Targets{UserIDs: []int64{2}}, func(pgx.Tx, PolicyActor) (auditwrite.Event, error) {
					return auditwrite.Event{}, errors.New("stale actor reached callback")
				})
			}()
			// Observe the blocked backend rather than relying on a fixed sleep.
			for {
				var waiting bool
				err = holder.QueryRow(ctx, `SELECT EXISTS(
					SELECT FROM pg_locks WHERE locktype='advisory' AND classid=745901 AND objid=1
					AND NOT granted AND pg_backend_pid()=ANY(pg_blocking_pids(pid)))`).Scan(&waiting)
				if err != nil {
					t.Fatal(err)
				}
				if waiting {
					break
				}
				select {
				case err := <-done:
					t.Fatalf("mutation escaped policy lock: %v", err)
				case <-time.After(5 * time.Millisecond):
				}
			}
			if err := holder.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			wantStatus(t, <-done, tc.status)
			if _, err := pool.Exec(ctx, tc.restore); err != nil {
				t.Fatal(err)
			}
		})
	}
}
