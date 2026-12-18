package account

import (
	"testing"

	"github.com/google/uuid"

	"go-web/server/internal/shared/security"
)

func TestProfileAndResetPostgres(t *testing.T) {
	s, pool := fixture(t)
	ctx := t.Context()
	admin := security.Actor{ID: 1, SessionID: uuid.NewString()}
	execute(t, pool, `UPDATE sys_configs SET value='false';
	INSERT INTO users(id,email,username,password_hash) VALUES (1,'admin@example.org','admin','fixture');
	INSERT INTO roles(id,name,code,system_key) VALUES (1,'admin','super_admin','super_admin');
	INSERT INTO user_roles(user_id,role_id) VALUES(1,1);
	INSERT INTO permissions(id,name,code) VALUES(1,'create','user:create'),(2,'reset','user:reset-password');
	INSERT INTO role_permissions(role_id,permission_id) VALUES (1,1),(1,2)`)
	execute(t, pool, `INSERT INTO auth_sessions(id,user_id,expires_at,expiration_mode) VALUES ($1,1,now()+interval '1 hour','fixed')`, admin.SessionID)
	created, err := s.Create(ctx, admin, registration())
	if err != nil {
		t.Fatal(err)
	}
	user, err := s.Lookup(ctx, created.Email, "")
	if err != nil {
		t.Fatal(err)
	}
	actor := security.Actor{ID: user.ID, SessionID: uuid.NewString()}
	execute(t, pool, `INSERT INTO auth_sessions(id,user_id,expires_at,expiration_mode) VALUES ($1,$2,now()+interval '1 hour','fixed')`, actor.SessionID, actor.ID)
	nick, email := "Nickname", " Changed@example.org "
	got, err := s.UpdateProfile(ctx, actor, UpdateProfileInput{Email: &email, Nickname: &nick})
	if err != nil || got.Nickname != nick || got.Username != created.Username || got.Email != "changed@example.org" || got.Roles == nil {
		t.Fatal(got, err)
	}
	dup := "admin"
	_, err = s.UpdateProfile(ctx, actor, UpdateProfileInput{Username: &dup})
	wantStatus(t, err, 409)
	wantStatus(t, s.ResetPassword(ctx, admin, admin.ID, "ValidExample73"), 403)
	if ok, err := s.ResetFromEmail(ctx, user, created.Email, "ValidExample73"); err != nil || ok {
		t.Fatal("old email accepted", err)
	}
	if err := s.ResetPassword(ctx, admin, user.ID, "AdminResetExample73"); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.ResetFromEmail(ctx, user, got.Email, "ValidExample73"); err != nil || ok {
		t.Fatal("old hash accepted", err)
	}
	_, err = s.UpdateProfile(ctx, actor, UpdateProfileInput{})
	wantStatus(t, err, 401)
	fresh, err := s.Lookup(ctx, got.Email, "")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := s.ResetFromEmail(ctx, fresh, got.Email, "ValidExample73"); err != nil || !ok {
		t.Fatal("current email challenge rejected", err)
	}
	checkDB(t, pool, `SELECT count(*)=4 AND count(DISTINCT action)=4 FROM operation_logs WHERE category='security'`)
}
