package account

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"go-web/server/internal/modules/system/sysconfig"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/password"
	"go-web/server/internal/shared/security"
	"go-web/server/internal/testutil"
)

type sequence struct{ atomic.Int64 }

func (s *sequence) NextID() (int64, error) { return s.Add(1) + 100, nil }

func execute(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) (*Service, *pgxpool.Pool) {
	t.Helper()
	pool := testutil.NewPostgres(t)
	execute(t, pool, `INSERT INTO sys_configs(id,name,key,type,value,is_built_in)
		VALUES(1,'register','sys.account.registerEnabled','boolean','true',true)`)
	s, ids := store.New(pool), new(sequence)
	return New(s, ids, password.NewHasher(password.WriteModeLegacy), auditwrite.New(s, ids)), pool
}

func checkDB(t *testing.T, pool *pgxpool.Pool, sql string) {
	t.Helper()
	var ok bool
	if err := pool.QueryRow(t.Context(), sql).Scan(&ok); err != nil || !ok {
		t.Fatalf("assertion %s: %v, %v", sql, ok, err)
	}
}

func registration() Registration {
	return Registration{" Person@Example.org ", "person_1", "Unique2026-Example"}
}

func TestRegistrationPostgres(t *testing.T) {
	s, pool := fixture(t)
	ctx := t.Context()
	input := registration()
	p, err := s.Register(ctx, input)
	if err != nil || p.ID == "" || p.Email != "person@example.org" || p.Status != 1 {
		t.Fatal(p, err)
	}
	user, err := s.Lookup(ctx, input.Email, "ignored")
	if err != nil || user.Username != input.Username {
		t.Fatal("email lookup", err)
	}
	if ok, err := s.passwords.Verify(ctx, input.Password, user.PasswordHash); err != nil || !ok {
		t.Fatal("registration password mismatch", err)
	}
	byName, err := s.Lookup(ctx, "", input.Username)
	if err != nil || byName != user {
		t.Fatal("username lookup", err)
	}
	if _, err := s.Lookup(ctx, "", "absent"); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("unexpected lookup result", err)
	}
	plain, err := s.Profile(ctx, user.ID)
	if err != nil || plain != p {
		t.Fatal("plain profile", err)
	}
	full, err := s.WithAccess(ctx, user.ID)
	if err != nil || full.Profile != p {
		t.Fatal("extended profile", err)
	}
	b, err := json.Marshal(full)
	if err != nil || strings.Contains(string(b), "password") || !strings.Contains(string(b), `"roles":[],"permissions":[],"menu":[]`) {
		t.Fatal("unexpected profile fields", err)
	}
	checkDB(t, pool, `SELECT (SELECT count(*) FROM auth_sessions)=0 AND
		(SELECT count(*) FROM operation_logs WHERE action='register' AND category='security' AND user_id IS NULL)=1`)
	_, err = s.Register(ctx, Registration{p.Email, "somebody", input.Password})
	wantStatus(t, err, 409)
	_, err = s.Register(ctx, Registration{"another@example.org", p.Username, input.Password})
	wantStatus(t, err, 409)
	execute(t, pool, "ALTER TABLE operation_logs ADD CONSTRAINT no_more_events CHECK(false) NOT VALID")
	got, err := s.Register(ctx, Registration{"another@example.org", "another", input.Password})
	if err == nil || got.ID != "" {
		t.Fatal("returned uncommitted user")
	}
	checkDB(t, pool, "SELECT count(*)=1 FROM users")
}

// Pause after the first policy read without relying on bcrypt timing.
type pausedHash struct {
	Passwords
	started chan struct{}
	resume  chan struct{}
}

func (h *pausedHash) Hash(ctx context.Context, value string) (string, error) {
	select {
	case h.started <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	select {
	case <-h.resume:
		return h.Passwords.Hash(ctx, value)
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func TestRegistrationDisabledDuringHashPostgres(t *testing.T) {
	s, pool := fixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	actor := security.Actor{ID: 1, SessionID: uuid.NewString()}
	execute(t, pool, `INSERT INTO users(id,email,username,password_hash) VALUES (1,'admin@example.org','admin','fixture');
		INSERT INTO roles(id,name,code) VALUES (1,'admin','admin');
		INSERT INTO user_roles(user_id,role_id) VALUES (1,1);
		INSERT INTO permissions(id,name,code) VALUES (1,'update','config:update');
		INSERT INTO role_permissions(role_id,permission_id) VALUES (1,1)`)
	execute(t, pool, `INSERT INTO auth_sessions(id,user_id,expires_at,expiration_mode) VALUES ($1,1,now()+interval '1 hour','fixed')`, actor.SessionID)
	configs := sysconfig.New(s.store, security.New(s.store, s.audit), s.ids)
	h := &pausedHash{s.passwords, make(chan struct{}), make(chan struct{})}
	s.passwords = h
	done := make(chan error, 1)
	go func() { _, err := s.Register(ctx, registration()); done <- err }()
	select {
	case <-h.started:
	case err := <-done:
		t.Fatal("unexpected early return", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	off := "false"
	_, err := configs.Update(ctx, actor, 1, sysconfig.UpdateInput{Value: &off})
	close(h.resume)
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, <-done, 403)
	checkDB(t, pool, `SELECT (SELECT count(*) FROM users)=1 AND
		(SELECT count(*) FROM operation_logs WHERE module='sys-config' AND action='update')=1
		AND NOT EXISTS(SELECT 1 FROM operation_logs WHERE action='register')`)
	for _, sql := range []string{
		"UPDATE sys_configs SET type='string',value='true'",
		"UPDATE sys_configs SET type='boolean',value='TRUE'",
		"DELETE FROM sys_configs",
	} {
		execute(t, pool, sql)
		_, err = s.Register(ctx, registration())
		wantStatus(t, err, 403)
	}
	execute(t, pool, "ALTER TABLE sys_configs RENAME TO config_offline")
	_, err = s.Register(ctx, registration())
	wantStatus(t, err, 503)
}

func TestConcurrentPasswordChangePostgres(t *testing.T) {
	s, pool := fixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	input := registration()
	if _, err := s.Register(ctx, input); err != nil {
		t.Fatal(err)
	}
	user, err := s.Lookup(ctx, "", input.Username)
	if err != nil {
		t.Fatal(err)
	}
	actor := security.Actor{ID: user.ID, SessionID: uuid.NewString()}
	execute(t, pool, `INSERT INTO auth_sessions(id,user_id,expires_at,expiration_mode,revoked_at,revoked_reason)
		VALUES ($1,$2,now()+interval '1 hour','fixed',NULL,NULL),
		(gen_random_uuid(),$2,now()+interval '1 day','sliding',NULL,NULL),
		(gen_random_uuid(),$2,now()+interval '1 day','fixed',now(),'logout')`, actor.SessionID, user.ID)
	wantStatus(t, s.ChangePassword(ctx, actor, "wrong", "Valid9-change"), 401)
	execute(t, pool, "ALTER TABLE operation_logs ADD CONSTRAINT deny_change CHECK(action <> 'change-password')")
	if err := s.ChangePassword(ctx, actor, input.Password, "Valid9-change"); err == nil {
		t.Fatal("change succeeded without audit")
	}
	checkDB(t, pool, "SELECT count(*)=2 FROM auth_sessions WHERE revoked_at IS NULL")
	execute(t, pool, "ALTER TABLE operation_logs DROP CONSTRAINT deny_change")

	// Both requests have verified the old hash before either can write.
	h := &pausedHash{s.passwords, make(chan struct{}, 2), make(chan struct{})}
	s.passwords = h
	type outcome struct {
		next string
		err  error
	}
	done := make(chan outcome, 2)
	for _, next := range []string{"Replacement-A42", "Replacement-B42"} {
		go func() { done <- outcome{next, s.ChangePassword(ctx, actor, input.Password, next)} }()
	}
	for range 2 {
		select {
		case <-h.started:
		case out := <-done:
			t.Fatal("early change return", out.err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	close(h.resume)
	winner, other := <-done, <-done
	if winner.err != nil {
		winner, other = other, winner
	}
	if winner.err != nil {
		t.Fatal(winner.err)
	}
	wantStatus(t, other.err, 401)
	updated, err := s.Lookup(ctx, input.Email, "")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := s.passwords.Verify(ctx, winner.next, updated.PasswordHash); err != nil || !ok {
		t.Fatal("incorrect winning password", err)
	}
	checkDB(t, pool, `SELECT count(*) FILTER (WHERE revoked_at IS NOT NULL)=3
		AND count(*) FILTER (WHERE revoked_reason='password-change')=2
		AND count(*) FILTER (WHERE revoked_reason='logout')=1 FROM auth_sessions`)
	checkDB(t, pool, `SELECT count(*)=1 FROM operation_logs WHERE action='change-password' AND category='security'`)
}
