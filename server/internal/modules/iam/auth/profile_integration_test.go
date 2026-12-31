package auth

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"go-web/server/internal/modules/iam/account"
	"go-web/server/internal/platform/store"
)

type accessReadKey struct{}

// Pause on either side of the grant read, keeping the profile transaction open
// while a different backend commits a full replacement of the grants.
type profileGrantRead struct {
	before  bool
	reached chan uint32
	resume  chan struct{}
}

func (g *profileGrantRead) TraceQueryStart(ctx context.Context, conn *pgx.Conn, query pgx.TraceQueryStartData) context.Context {
	if !strings.HasPrefix(query.SQL, "-- name: AccessViewSnapshot ") {
		return ctx
	}
	if g.before {
		g.pause(ctx, conn)
	}
	return context.WithValue(ctx, accessReadKey{}, true)
}

func (g *profileGrantRead) TraceQueryEnd(ctx context.Context, conn *pgx.Conn, query pgx.TraceQueryEndData) {
	if !g.before && query.Err == nil && ctx.Value(accessReadKey{}) == true {
		g.pause(ctx, conn)
	}
}

func (g *profileGrantRead) pause(ctx context.Context, conn *pgx.Conn) {
	select {
	case g.reached <- conn.PgConn().PID():
	case <-ctx.Done():
		return
	}
	select {
	case <-g.resume:
	case <-ctx.Done():
	}
}

func TestUpdateProfileGrantSnapshotPostgres(t *testing.T) {
	for _, tc := range []struct {
		name              string
		before            bool
		permissions, menu []string
	}{
		{"commit before grants read", true, []string{"3"}, []string{}},
		{"commit after grants read", false, []string{"1", "2"}, []string{"9007199254740993"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setup(t)
			f.member()
			f.exec(`
				INSERT INTO roles (id,name,code,status) VALUES (1,'first','first',1),(2,'second','second',1),(3,'inactive','inactive',0);
				INSERT INTO user_roles (user_id,role_id) VALUES (1,1),(1,2),(1,3);
				INSERT INTO permissions (id,name,code) VALUES (1,'first','first'),(2,'second','second'),(3,'new','new'),(4,'inactive','inactive');
				INSERT INTO role_permissions (role_id,permission_id) VALUES (1,1),(1,2),(2,2),(3,4);
				INSERT INTO menus (id,name,code,type) VALUES (9007199254740993,'root','root',0),(9007199254740994,'inactive','inactive',0);
				INSERT INTO role_menus (role_id,menu_id) VALUES (1,9007199254740993),(2,9007199254740993),(3,9007199254740994);
			`)
			login := f.want(200, http.MethodPost, "login", loginBody, "", "")
			gate := &profileGrantRead{tc.before, make(chan uint32, 1), make(chan struct{})}
			cfg := f.pool.Config()
			cfg.ConnConfig.Tracer = gate
			traced, err := pgxpool.NewWithConfig(t.Context(), cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer traced.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			f.s.accounts = account.New(store.New(traced), f.ids, nil, f.s.audit)

			done := make(chan response, 1)
			go func() {
				done <- f.requestContext(ctx, http.MethodPut, "me", `{"nickname":"Updated profile"}`, login.access(), "")
			}()
			select {
			case pid := <-gate.reached:
				err := pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
					if tx.Conn().PgConn().PID() == pid {
						t.Error("grant replacement used the profile backend")
					}
					_, err := tx.Exec(ctx, `
						DELETE FROM role_permissions WHERE role_id IN (1,2);
						INSERT INTO role_permissions (role_id,permission_id) VALUES (1,3);
						DELETE FROM role_menus WHERE role_id IN (1,2);
					`)
					return err
				})
				if err != nil {
					t.Fatal(err)
				}
			case early := <-done:
				t.Fatalf("PUT returned before grant replacement: %+v", early)
			case <-ctx.Done():
				t.Fatal("PUT did not reach the grant read")
			}
			// Ensure the second transaction committed while the PUT was paused.
			f.check(`SELECT EXISTS(SELECT FROM role_permissions WHERE role_id=1 AND permission_id=3)
				AND NOT EXISTS(SELECT FROM role_menus WHERE role_id IN (1,2))
				AND NOT EXISTS(SELECT FROM operation_logs WHERE action='update-profile')`)
			close(gate.resume)
			var updated response
			select {
			case updated = <-done:
			case <-ctx.Done():
				t.Fatal("PUT did not finish")
			}
			if updated.code != 200 || updated.data["nickname"] != "Updated profile" {
				t.Fatalf("PUT /auth/me = %+v", updated)
			}
			wantProfileGrants(t, updated.data, tc.permissions, tc.menu)
			// Subsequent GET must use the newly committed grants.
			f.s.accounts = account.New(f.s.store, f.ids, nil, f.s.audit)
			current := f.want(200, http.MethodGet, "me?includeAccess=true", "", login.access(), "")
			wantProfileGrants(t, current.data, []string{"3"}, []string{})
			f.check(`SELECT (SELECT nickname='Updated profile' FROM users WHERE id=1)
				AND (SELECT count(*)=1 FROM operation_logs WHERE action='update-profile'
				AND status=1 AND params::jsonb='{"targetId":"1"}'::jsonb)`)
		})
	}
}

func TestProfileGrantTimestampsPostgres(t *testing.T) {
	f := setup(t)
	f.member()
	f.exec(`
		INSERT INTO roles (id,name,code,created_at,updated_at) VALUES
			(9007199254740993,'imported role','imported-role',timestamp '10000-01-01 12:34:56.123456',timestamp '0002-12-31 23:59:59.456789 BC');
		INSERT INTO permissions (id,name,code,created_at,updated_at) VALUES
			(9007199254740994,'imported permission','imported-permission',timestamp '294276-12-31 23:59:59.999999',timestamp '2025-12-31 23:59:59.123999');
		INSERT INTO menus (id,name,code,type,created_at,updated_at) VALUES
			(9007199254740995,'imported menu','imported-menu',0,timestamp '4713-11-24 00:00:00.234567 BC',timestamp 'infinity');
		INSERT INTO user_roles (user_id,role_id) VALUES (1,9007199254740993);
		INSERT INTO role_permissions (role_id,permission_id) VALUES (9007199254740993,9007199254740994);
		INSERT INTO role_menus (role_id,menu_id) VALUES (9007199254740993,9007199254740995);
	`)
	login := f.want(200, http.MethodPost, "login", loginBody, "", "")
	for _, request := range []struct{ method, path, body string }{
		{http.MethodGet, "me?includeAccess=true", ""},
		{http.MethodPut, "me", `{"nickname":"Updated profile"}`},
	} {
		t.Run(request.method, func(t *testing.T) {
			profile := f.request(request.method, request.path, request.body, login.access(), "")
			if profile.code != http.StatusOK {
				t.Fatalf("%s /auth/%s = %d, want 200", request.method, request.path, profile.code)
			}
			for _, grant := range []struct{ field, id, created, updated string }{
				{"roles", "9007199254740993", "10000-01-01T12:34:56.123Z", "-0001-12-31T23:59:59.456Z"},
				{"permissions", "9007199254740994", "294276-12-31T23:59:59.999Z", "2025-12-31T23:59:59.123Z"},
				{"menu", "9007199254740995", "-4712-11-24T00:00:00.234Z", "0001-01-01T00:00:00.000Z"},
			} {
				rows, ok := profile.data[grant.field].([]any)
				if !ok || len(rows) != 1 {
					t.Errorf("%s = %v, want one grant", grant.field, profile.data[grant.field])
					continue
				}
				row, ok := rows[0].(map[string]any)
				if !ok || row["id"] != grant.id || row["createdAt"] != grant.created || row["updatedAt"] != grant.updated {
					t.Errorf("%s = %v, want ID %s, createdAt %s, updatedAt %s", grant.field, rows[0], grant.id, grant.created, grant.updated)
				}
			}
		})
	}
	f.check(`SELECT EXISTS(SELECT FROM users WHERE id=1 AND nickname='Updated profile')`)
}

func wantProfileGrants(t *testing.T, data map[string]any, permissions, menus []string) {
	t.Helper()
	for field, want := range map[string][]string{"roles": {"1", "2"}, "permissions": permissions, "menu": menus} {
		rows, ok := data[field].([]any)
		if !ok {
			t.Fatalf("%s must be an array: %v", field, data[field])
		}
		ids := make([]string, len(rows))
		for i, row := range rows {
			ids[i], _ = row.(map[string]any)["id"].(string)
		}
		if !reflect.DeepEqual(ids, want) {
			t.Errorf("%s IDs = %v, want %v", field, ids, want)
		}
	}
}
