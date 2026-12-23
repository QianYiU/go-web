package online

import (
	"testing"

	"github.com/google/uuid"

	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/adminform/admintest"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/shared/security"
)

func TestOnlinePageAndKickoutPostgres(t *testing.T) {
	var svc *Service
	f := admintest.New(t, func(st *store.Store, policy *security.Policy, _ auditwrite.IDSource) *Service {
		svc = New(st, policy)
		return svc
	})
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.Pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`
		INSERT INTO permissions (id,name,code) VALUES (201,'view','online:view'),(202,'kickout','online:kickout');
		INSERT INTO role_permissions (role_id,permission_id) VALUES (1,201),(1,202),(2,201),(2,202);
		INSERT INTO users(id,email,username,password_hash,status) VALUES (4,'disabled@example.com','disabled','test',0);
		INSERT INTO auth_sessions(id,user_id,expires_at,expiration_mode,created_at)
		VALUES ('00000000-0000-4000-8000-000000000004',4,now()+interval '1 hour','fixed',now()),
			('00000000-0000-4000-8000-000000000005',3,now()-interval '1 hour','fixed',now()),
			('00000000-0000-4000-8000-000000000006',3,now()+interval '1 hour','fixed',now()+interval '1 minute');
	`)
	f.Do(t, "manager", "GET", "/online-user", "", 410)
	f.Do(t, "reader", "GET", "/online-user", "", 403)
	f.Do(t, "manager", "GET", "/online-user/page?page=0", "", 400)
	page := f.Do(t, "manager", "GET", "/online-user/page?pageSize=1", "", 200).(map[string]any)
	list := page["list"].([]any)
	target := "00000000-0000-4000-8000-000000000006"
	if len(list) != 1 || list[0].(map[string]any)["sessionId"] != target || page["total"] != float64(4) || page["totalPages"] != float64(4) {
		t.Fatalf("unexpected online page: %v", page)
	}
	ownerSession := "00000000-0000-4000-8000-000000000001"
	f.Do(t, "manager", "DELETE", "/online-user/"+ownerSession, "", 403)
	f.Do(t, "manager", "DELETE", "/online-user/not-a-uuid", "", 400)
	actor := security.Actor{ID: 2, SessionID: "00000000-0000-4000-8000-000000000002"}
	id := uuid.MustParse(target)
	exec(`ALTER TABLE operation_logs ADD CONSTRAINT block_kickout CHECK (action <> 'kickout') NOT VALID;`)
	if err := svc.Kickout(t.Context(), actor, id); err == nil {
		t.Fatal("kickout committed without a security audit")
	}
	after, err := svc.List(t.Context(), httpx.PageRequest{})
	if err != nil || after.Total != 4 {
		t.Fatalf("failed kickout changed online devices: %v / %v", after, err)
	}
	exec(`ALTER TABLE operation_logs DROP CONSTRAINT block_kickout;`)
	if err := svc.Kickout(t.Context(), actor, id); err != nil {
		t.Fatal(err)
	}
	after, err = svc.List(t.Context(), httpx.PageRequest{})
	if err != nil || after.Total != 3 {
		t.Fatalf("kickout removed the wrong devices: %v / %v", after, err)
	}
	var reason string
	if err := f.Pool.QueryRow(t.Context(), `SELECT revoked_reason FROM auth_sessions WHERE id=$1`, target).Scan(&reason); err != nil || reason != "kickout" {
		t.Fatalf("kickout reason: %q / %v", reason, err)
	}
	if err := svc.Kickout(t.Context(), actor, uuid.New()); err != nil {
		t.Fatalf("missing session must be an idempotent success: %v", err)
	}
}
