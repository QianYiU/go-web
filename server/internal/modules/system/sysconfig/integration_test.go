package sysconfig

import (
	"errors"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/security"
	"go-web/server/internal/testutil"
)

const managerSession = "00000000-0000-4000-8000-000000000001"

type fixtureIDs struct{ next atomic.Int64 }

func (ids *fixtureIDs) NextID() (int64, error) { return ids.next.Add(1), nil }

type unavailableIDs struct{ err error }

func (ids unavailableIDs) NextID() (int64, error) { return 0, ids.err }

func settingsFixture(t *testing.T) (*pgxpool.Pool, *Service, security.Actor) {
	t.Helper()
	pool := testutil.NewPostgres(t)
	_, err := pool.Exec(t.Context(), `
		INSERT INTO users (id,email,username,password_hash) VALUES (1,'manager@example.test','manager','hash');
		INSERT INTO auth_sessions (id,user_id,expires_at,expiration_mode)
			VALUES ('00000000-0000-4000-8000-000000000001',1,now()+interval '1 day','fixed');
		INSERT INTO roles (id,name,code,status) VALUES (1,'Manager','manager',1);
		INSERT INTO user_roles (user_id,role_id) VALUES (1,1);
		INSERT INTO permissions (id,name,code,status) VALUES (1,'Edit config','config:update',1);
		INSERT INTO role_permissions (role_id,permission_id) VALUES (1,1);
	`)
	if err != nil {
		t.Fatal(err)
	}
	s := store.New(pool)
	ids := new(fixtureIDs)
	ids.next.Store(100)
	policy := security.New(s, auditwrite.New(s, ids))
	actor, err := policy.Current(t.Context(), 1, managerSession)
	if err != nil {
		t.Fatal(err)
	}
	return pool, New(s, policy, ids), actor
}

func TestPostgresConfigCRUDAndAudit(t *testing.T) {
	pool, svc, actor := settingsFixture(t)
	ctx := t.Context()
	if all, err := svc.FindAll(ctx); err != nil || all == nil || len(all) != 0 {
		t.Fatalf("empty list = %+v, %v", all, err)
	}
	a, err := svc.Create(ctx, actor, CreateInput{Name: "A", Key: "custom.a", Value: "PRIVATE_VALUE", Desc: "PRIVATE_DESC"})
	if err != nil || a.Type != "string" || a.IsBuiltIn || a.Desc.String != "PRIVATE_DESC" {
		t.Fatalf("created = %+v, %v", a, err)
	}
	b, err := svc.Create(ctx, actor, CreateInput{Name: "B", Key: "custom.b", Value: "false", Type: ptr("boolean")})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.Create(ctx, actor, CreateInput{Name: "Duplicate", Key: a.Key, Value: "value"})
	requireStatus(t, err, http.StatusConflict)
	_, err = svc.Update(ctx, actor, b.ID, UpdateInput{Key: ptr(a.Key)})
	requireStatus(t, err, http.StatusConflict)
	_, err = svc.Update(ctx, actor, b.ID, UpdateInput{Key: ptr(RegisterEnabledKey)})
	requireStatus(t, err, http.StatusBadRequest)
	updated, err := svc.Update(ctx, actor, a.ID, UpdateInput{Key: ptr("custom.renamed"), Value: ptr("NEW_PRIVATE_VALUE"), Desc: ptr("")})
	if err != nil || updated.Name != a.Name || updated.Type != a.Type || updated.Desc != a.Desc || !updated.UpdatedAt.Time.After(a.CreatedAt.Time) {
		t.Fatalf("updated = %+v, %v", updated, err)
	}
	if got, err := svc.FindByKey(ctx, updated.Key); err != nil || got.ID != a.ID {
		t.Fatalf("find by key = %+v, %v", got, err)
	}
	if got, err := svc.FindByID(ctx, a.ID); err != nil || got.Key != updated.Key {
		t.Fatalf("find by ID = %+v, %v", got, err)
	}
	if err := svc.Delete(ctx, actor, a.ID); err != nil {
		t.Fatal(err)
	}
	_, err = svc.FindByID(ctx, a.ID)
	requireStatus(t, err, http.StatusNotFound)
	requireStatus(t, svc.Delete(ctx, actor, a.ID), http.StatusNotFound)
	var count int
	var safe, changed bool
	err = pool.QueryRow(ctx, `SELECT count(*), bool_and(params NOT LIKE '%PRIVATE%' AND username='manager'),
		bool_or(action='update' AND params::jsonb->>'key'='custom.a'
			AND params::jsonb->'changedFields' @> '["key", "value", "desc"]'::jsonb)
		FROM operation_logs WHERE module='sys-config' AND category='security'`).Scan(&count, &safe, &changed)
	if err != nil || count != 4 || !safe || !changed {
		t.Fatalf("audit count=%d, safe=%v, changed=%v, err=%v", count, safe, changed, err)
	}
}

func TestPostgresConfigProtectedKeysAndAuditRollback(t *testing.T) {
	pool, svc, actor := settingsFixture(t)
	ctx := t.Context()
	_, err := pool.Exec(ctx, `INSERT INTO sys_configs (id,name,key,value,type,is_built_in) VALUES
		(1,'App name','sys.app.name','YIU','string',false),
		(2,'App version','sys.app.version','1','string',true),
		(3,'Upload size','sys.upload.maxSize','10','number',true),
		(4,'Default password','sys.user.defaultPassword','unused','string',true),
		(5,'Captcha','sys.login.captchaEnabled','false','boolean',true),
		(6,'Registration','sys.account.registerEnabled','true','boolean',true),
		(7,'System extension','system.extension','old','string',true)`)
	if err != nil {
		t.Fatal(err)
	}
	for id := int64(1); id <= 6; id++ {
		row, err := svc.FindByID(ctx, id)
		if err != nil || (ReadOnlyReason(row.Key) != "") != (id < 6) {
			t.Fatalf("read-only policy for %+v: %v", row, err)
		}
		_, err = svc.Create(ctx, actor, CreateInput{Name: "Reserved", Key: row.Key, Value: "value"})
		requireStatus(t, err, http.StatusBadRequest)
		_, err = svc.Update(ctx, actor, id, UpdateInput{Key: ptr("other.key")})
		requireStatus(t, err, http.StatusBadRequest)
		requireStatus(t, svc.Delete(ctx, actor, id), http.StatusBadRequest)
		if id < 6 {
			_, err = svc.Update(ctx, actor, id, UpdateInput{Value: ptr("changed")})
			requireStatus(t, err, http.StatusBadRequest)
		}
	}
	for _, input := range []UpdateInput{
		{Type: ptr("string")}, {Value: ptr("TRUE")}, {Value: ptr(" false")},
	} {
		_, err := svc.Update(ctx, actor, 6, input)
		requireStatus(t, err, http.StatusBadRequest)
	}
	for _, input := range []UpdateInput{{Key: ptr("other.key")}, {Type: ptr("boolean")}} {
		_, err := svc.Update(ctx, actor, 7, input)
		requireStatus(t, err, http.StatusBadRequest)
	}
	requireStatus(t, svc.Delete(ctx, actor, 7), http.StatusBadRequest)
	if row, err := svc.Update(ctx, actor, 7, UpdateInput{Value: ptr("new")}); err != nil || row.Value != "new" {
		t.Fatalf("editable built-in value = %+v, %v", row, err)
	}
	registration, err := svc.Update(ctx, actor, 6, UpdateInput{Value: ptr("false")})
	if err != nil || registration.Value != "false" || registration.Type != "boolean" {
		t.Fatalf("registration = %+v, %v", registration, err)
	}
	broken := errors.New("audit IDs unavailable")
	failingPolicy := security.New(svc.store, auditwrite.New(svc.store, unavailableIDs{err: broken}))
	failing := New(svc.store, failingPolicy, svc.ids)
	if _, err := failing.Update(ctx, actor, 6, UpdateInput{Value: ptr("true")}); !errors.Is(err, broken) {
		t.Fatalf("update with failed audit = %v", err)
	}
	registration, err = svc.FindByKey(ctx, RegisterEnabledKey)
	if err != nil || registration.Value != "false" {
		t.Fatalf("registration changed after rollback: %+v, %v", registration, err)
	}
	var count int
	err = pool.QueryRow(ctx, `SELECT count(*) FROM operation_logs WHERE module='sys-config' AND action='update'
		AND params::jsonb @> '{"key":"sys.account.registerEnabled","oldEnabled":true,"newEnabled":false}'::jsonb`).Scan(&count)
	if err != nil || count != 1 {
		t.Fatalf("registration audit count = %d, %v", count, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE permissions SET status=0 WHERE code='config:update'`); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Update(ctx, actor, 6, UpdateInput{Value: ptr("true")})
	requireStatus(t, err, http.StatusForbidden)
}
