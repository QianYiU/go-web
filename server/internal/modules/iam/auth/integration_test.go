package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"go-web/server/internal/api"
	"go-web/server/internal/modules/iam/account"
	"go-web/server/internal/platform/cache"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/seed"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/password"
	"go-web/server/internal/shared/security"
	"go-web/server/internal/testutil"
)

type ids struct{ last atomic.Int64 }

func (i *ids) NextID() (int64, error) { return i.last.Add(1) + 100000000000000000, nil }

type fixture struct {
	t      *testing.T
	pool   *pgxpool.Pool
	router http.Handler
	s      *Service
	ids    *ids
}

func setup(t *testing.T) *fixture {
	t.Helper()
	addr := os.Getenv("GO_WEB_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("GO_WEB_TEST_REDIS_ADDR is unset")
	}
	index, err := strconv.Atoi(os.Getenv("GO_WEB_TEST_REDIS_DB"))
	if err != nil {
		t.Fatal(err)
	}
	pool := testutil.NewPostgres(t)
	prefix := "go-web:auth:" + uuid.NewString()
	client, err := cache.New(cache.Options{Addr: addr, Password: os.Getenv("GO_WEB_TEST_REDIS_PASSWORD"), DB: index, Prefix: prefix})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		defer client.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var keys []string
		it := client.Redis().Scan(ctx, 0, prefix+":*", 100).Iterator()
		for it.Next(ctx) {
			keys = append(keys, it.Val())
		}
		if err := it.Err(); err != nil {
			t.Error(err)
		}
		if len(keys) > 0 {
			if err := client.Redis().Del(ctx, keys...).Err(); err != nil {
				t.Error(err)
			}
		}
	})
	cfg := testConfig()
	st := store.New(pool)
	id := new(ids)
	h := password.NewHasher(password.WriteModeLegacy)
	audit := auditwrite.New(st, id)
	policy := security.New(st, audit)
	accounts := account.New(st, id, h, audit)
	s := New(cfg, st, accounts, policy, h, audit, id, client)
	router, err := api.NewRouter(cfg, api.Dependencies{CheckDatabase: pool.Ping, Limiter: client, Authenticate: s.Authenticate, Audit: audit}, s.Register)
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{t: t, pool: pool, router: router, s: s, ids: id}
}

func (f *fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.pool.Exec(f.t.Context(), sql, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) check(sql string, args ...any) {
	f.t.Helper()
	var ok bool
	if err := f.pool.QueryRow(f.t.Context(), sql, args...).Scan(&ok); err != nil || !ok {
		f.t.Fatalf("failed check %s: %v", sql, err)
	}
}

type response struct {
	code   int
	cookie *http.Cookie
	data   map[string]any
}

func (r response) access() string {
	v, _ := r.data["accessToken"].(string)
	return v
}

func (f *fixture) request(method, path, body, access, refresh string) response {
	return f.requestContext(f.t.Context(), method, path, body, access, refresh)
}

func (f *fixture) requestContext(ctx context.Context, method, path, body, access, refresh string) response {
	r := httptest.NewRequestWithContext(ctx, method, "/v2/auth/"+path, strings.NewReader(body))
	r.RemoteAddr = "192.0.2.4:5678"
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("User-Agent", "go-web auth test")
	if access != "" {
		r.Header.Set("Authorization", "Bearer "+access)
	}
	if refresh != "" {
		r.AddCookie(&http.Cookie{Name: refreshCookie, Value: refresh})
	}
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, r)
	var envelope struct {
		Success bool           `json:"success"`
		Data    map[string]any `json:"data"`
	}
	if json.Unmarshal(w.Body.Bytes(), &envelope) != nil || envelope.Success != (w.Code < 400) {
		f.t.Errorf("invalid response envelope %s %s (%d)", method, path, w.Code)
	}
	res := response{code: w.Code, data: envelope.Data}
	if cookies := w.Result().Cookies(); len(cookies) > 0 {
		res.cookie = cookies[0]
	}
	return res
}

func (f *fixture) want(status int, method, path, body, access, refresh string) response {
	f.t.Helper()
	r := f.request(method, path, body, access, refresh)
	if r.code != status {
		f.t.Fatalf("%s %s: got %d, want %d", method, path, r.code, status)
	}
	if status == 200 && (path == "login" || path == "refresh") {
		if r.cookie == nil || r.cookie.Value == "" || len(r.data) != 1 || r.access() == "" {
			f.t.Fatal("expected a cookie and only accessToken")
		}
	}
	if path == "logout" || path == "password" && status == 200 || path == "refresh" && status >= 400 {
		if r.cookie == nil || r.cookie.Value != "" || r.cookie.MaxAge >= 0 {
			f.t.Fatal("refresh cookie not cleared")
		}
	}
	return r
}

const loginBody = `{"username":"member","password":"working"}`

// Stub only the slow password comparison for session-state and limiter tests.
// The seeded route test below exercises both real password formats.
type verifyFunc func(string, string) (password.LoginResult, error)

func (v verifyFunc) VerifyForLogin(_ context.Context, plain, hash string) (password.LoginResult, error) {
	return v(plain, hash)
}
func (f *fixture) member() {
	f.exec(`INSERT INTO users(id,username,email,password_hash) VALUES(1,'member','member@example.org','stored')`)
	f.s.passwords = verifyFunc(func(plain, hash string) (password.LoginResult, error) {
		return password.LoginResult{Valid: plain == "working" && hash == "stored"}, nil
	})
}

func TestSeededHTTPPostgres(t *testing.T) {
	f := setup(t)
	t.Setenv("SEED_SUPER_ADMIN_EMAIL", "owner@example.org")
	t.Setenv("SEED_SUPER_ADMIN_USERNAME", "owner")
	t.Setenv("SEED_SUPER_ADMIN_PASSWORD", "Owner-Auth-Test-2026")
	t.Setenv("SEED_CREATE_DEMO_USERS", "false")
	if _, err := seed.New(f.s.store, f.ids, password.WriteModeLegacy).Initialize(t.Context(), seed.LoadSettings("production")); err != nil {
		t.Fatal(err)
	}
	body := `{"email":" Owner@example.org ","password":"Owner-Auth-Test-2026","extra":true}`
	f.s.passwords = password.NewHasher(password.WriteModeScryptV1)
	login := f.want(200, "POST", "login", body, "", "")
	if login.cookie.Expires.IsZero() || !login.cookie.Secure || !login.cookie.HttpOnly || login.cookie.Path != "/v2/auth" {
		t.Fatal("invalid persistent cookie")
	}
	token, err := base64.RawURLEncoding.DecodeString(login.cookie.Value)
	if err != nil || len(token) != 32 {
		t.Fatal("invalid refresh credential")
	}
	f.check(`SELECT count(*)=1 FROM refresh_tokens WHERE token_hash=$1 AND is_persistent`, f.s.digest(login.cookie.Value))
	f.check(`SELECT password_hash LIKE '$scrypt$v1$%' AND last_login_ip='192.0.2.4' AND last_login_at IS NOT NULL FROM users WHERE username='owner'`)
	f.check(`SELECT count(*)=1 FROM login_logs WHERE username='owner' AND status=1 AND user_agent='go-web auth test'`)
	f.check(`SELECT count(*)=1 FROM operation_logs WHERE category='security' AND action='login' AND status=1`)
	f.want(401, "GET", "me", "", "", "")
	f.want(400, "GET", "me?includeAccess=1", "", login.access(), "")
	f.want(400, "GET", "me?includeAccess=true&includeAccess=false", "", login.access(), "")
	profile := f.want(200, "GET", "me", "", login.access(), "").data
	if profile["username"] != "owner" || profile["id"] == nil {
		t.Fatal("missing profile")
	}
	for _, key := range []string{"menu", "roles", "permissions", "passwordHash", "allowedActions"} {
		if _, exists := profile[key]; exists {
			t.Errorf("unexpected field %s", key)
		}
	}
	full := f.want(200, "GET", "me?includeAccess=true", "", login.access(), "").data
	for key, want := range map[string]int{"roles": 1, "permissions": 54, "menu": 2} {
		if got, ok := full[key].([]any); !ok || len(got) != want {
			t.Errorf("invalid %s", key)
		}
	}
	f.exec("UPDATE permissions SET status=0 WHERE code='user:view'")
	actor, err := f.s.Authenticate(t.Context(), login.access())
	if err != nil || actor.Require("user:view") == nil {
		t.Fatal("grant removal did not apply")
	}
	f.want(400, "PUT", "me", `{"status":1}`, login.access(), "")
	updated := f.want(200, "PUT", "me", `{"nickname":"New","gender":"2"}`, login.access(), "")
	if updated.data["nickname"] != "New" || updated.data["menu"] == nil {
		t.Fatal("profile update")
	}
	next := f.want(200, "POST", "refresh", "", "", login.cookie.Value)
	if next.access() == login.access() || next.cookie.Value == login.cookie.Value {
		t.Fatal("missing rotation")
	}
	f.want(400, "PUT", "password", `{"oldPassword":"x","password":"Changed123!","extra":true}`, next.access(), "")
	f.want(200, "PUT", "password", `{"oldPassword":"Owner-Auth-Test-2026","password":"Changed-Auth-2026"}`, next.access(), "")
	f.want(401, "GET", "me", "", next.access(), "")
	f.want(401, "POST", "refresh", "", "", next.cookie.Value)
	f.check("SELECT count(*)=1 FROM auth_sessions WHERE revoked_reason='password-change'")
}

func TestRegistrationPostgres(t *testing.T) {
	f := setup(t)
	body := `{"email":"  Member@Example.org ","username":"member","password":"Valid-Auth-2026","role":"super_admin"}`
	f.want(403, "POST", "signup", body, "", "")
	f.exec(`INSERT INTO sys_configs(id,name,key,value,type) VALUES(1,'registration','sys.account.registerEnabled','true','boolean')`)
	for _, path := range []string{"signup", "register"} {
		res := f.want(201, "POST", path, strings.ReplaceAll(body, "ember", path), "", "")
		if res.cookie != nil || res.data["email"] != "m"+path+"@example.org" || res.data["roles"] == nil || res.data["passwordHash"] != nil {
			t.Fatal("unexpected registration response")
		}
	}
	f.check("SELECT NOT EXISTS(SELECT 1 FROM auth_sessions) AND NOT EXISTS(SELECT 1 FROM user_roles)")
}

func TestRefreshRacePostgres(t *testing.T) {
	f := setup(t)
	f.member()
	old := f.want(200, "POST", "login", loginBody, "", "")
	results := make(chan response, 2)
	start := make(chan struct{})
	for range 2 {
		go func() {
			<-start
			results <- f.request("POST", "refresh", "", "", old.cookie.Value)
		}()
	}
	close(start)
	winner, loser := <-results, <-results
	if winner.code != 200 {
		winner, loser = loser, winner
	}
	if winner.code != 200 || loser.code != 401 || loser.cookie == nil || loser.cookie.MaxAge >= 0 || winner.cookie == nil || winner.access() == "" {
		t.Fatalf("refresh outcomes %d, %d", winner.code, loser.code)
	}
	f.check("SELECT count(*)=1 FROM auth_sessions WHERE revoked_at IS NOT NULL AND revoked_reason='refresh-replay'")
	f.check("SELECT count(*)=2 AND count(used_at)=1 FROM refresh_tokens")
	f.check("SELECT count(*)=2 AND count(DISTINCT action)=2 FROM operation_logs WHERE category='security' AND action IN ('refresh','refresh-replay') AND status=1")
	f.want(401, "GET", "me", "", winner.access(), "")
	f.want(401, "POST", "refresh", "", "", winner.cookie.Value)
	f.want(401, "POST", "refresh", "", "", "")
}

func TestSessionModesPostgres(t *testing.T) {
	f := setup(t)
	f.member()
	f.s.jwt.RefreshMode = "fixed"
	a := f.want(200, "POST", "login", loginBody, "", "")
	f.s.jwt.RefreshMode = "sliding"
	f.s.jwt.RefreshExpiresIn = time.Hour
	b := f.want(200, "POST", "login", `{"username":"member","password":"working","rememberMe":false}`, "", "")
	if !b.cookie.Expires.IsZero() {
		t.Fatal("rememberMe=false persisted")
	}
	fixed := f.want(200, "POST", "refresh", "", "", a.cookie.Value)
	if !fixed.cookie.Expires.Equal(a.cookie.Expires) {
		t.Fatal("fixed expiry changed")
	}
	f.s.jwt.RefreshMode = "fixed"
	f.s.jwt.RefreshExpiresIn = 2 * time.Hour
	sliding := f.want(200, "POST", "refresh", "", "", b.cookie.Value)
	if !sliding.cookie.Expires.IsZero() {
		t.Fatal("session-only cookie persisted on rotation")
	}
	f.check(`SELECT count(*)=1 FROM auth_sessions WHERE expiration_mode='sliding' AND expires_at>(now() AT TIME ZONE 'UTC')+interval '110 minutes'`)
	f.want(200, "POST", "logout", "", sliding.access(), fixed.cookie.Value)
	f.want(401, "GET", "me", "", fixed.access(), "")
	f.want(200, "GET", "me", "", sliding.access(), "")
	owner, ok := f.s.verify(sliding.access(), false)
	if !ok {
		t.Fatal("missing claims")
	}
	expired := sign(t, jwt.MapClaims{"sub": "1", "sid": owner.SessionID.String(), "jti": uuid.NewString(), "type": "access", "exp": time.Now().Add(-time.Minute).Unix()}, jwt.SigningMethodHS256, f.s.jwt.Secret)
	f.want(200, "POST", "logout", "", "bogus", "unknown")
	f.want(200, "GET", "me", "", sliding.access(), "")
	for range 2 {
		f.want(200, "POST", "logout", "", expired, "unknown")
	}
	f.want(401, "GET", "me", "", sliding.access(), "")
	f.check("SELECT count(*)=2 FROM auth_sessions WHERE revoked_reason='logout'")
	f.check("SELECT count(*)=3 FROM operation_logs WHERE action='logout' AND category='security' AND status=1")
	c := f.want(200, "POST", "login", loginBody, "", "")
	f.exec("UPDATE auth_sessions SET expires_at=(now() AT TIME ZONE 'UTC')-interval '1 second' WHERE revoked_at IS NULL")
	f.want(401, "GET", "me", "", c.access(), "")
	f.want(401, "POST", "refresh", "", "", c.cookie.Value)
	f.check("SELECT count(*)=1 FROM auth_sessions WHERE revoked_at IS NULL")
}

func TestLoginAttemptsPostgres(t *testing.T) {
	f := setup(t)
	f.member()
	ctx := t.Context()
	const bad = `{"username":"member","password":"bad"}`
	const badEmail = `{"email":"MEMBER@example.org","password":"bad"}`
	key, _ := f.s.attemptKey("account", "user:1")
	ip, _ := f.s.attemptKey("ip", "192.0.2.4")
	f.want(401, "POST", "login", bad, "", "")
	f.want(200, "POST", "login", loginBody, "", "")
	if n, err := f.s.cache.Redis().Exists(ctx, key).Result(); err != nil || n != 0 || f.s.local.count(key, false) != 0 || f.s.local.count(ip, false) != 1 {
		t.Fatal("success must clear only the account budget")
	}
	for i := range accountLimit {
		body := bad
		if i%2 == 0 {
			body = badEmail
		}
		f.want(401, "POST", "login", body, "", "")
	}
	if remaining, err := f.s.cache.Redis().PTTL(ctx, key).Result(); err != nil || remaining <= 0 || remaining > attemptWindow {
		t.Fatal("counter TTL")
	}
	other := &Service{cache: f.s.cache}
	if other.checkAttempts(ctx, key, accountLimit) == nil {
		t.Fatal("second instance ignored shared counter")
	}
	f.want(429, "POST", "login", loginBody, "", "")
	if err := f.s.cache.Redis().Del(ctx, key).Err(); err != nil {
		t.Fatal(err)
	}
	f.want(429, "POST", "login", loginBody, "", "")
	for i := range ipLimit - accountLimit - 1 {
		f.want(401, "POST", "login", fmt.Sprintf(`{"username":"unknown-%d","password":"x"}`, i), "", "")
	}
	f.want(429, "POST", "login", `{"username":"unrelated","password":"bad"}`, "", "")
	f.check("SELECT count(*)=20 FROM login_logs WHERE status=0 AND message='Invalid credentials'")
}

func TestAuditRollbackAndSSOPostgres(t *testing.T) {
	f := setup(t)
	f.member()
	first := f.want(200, "POST", "login", loginBody, "", "")
	f.s.jwt.SingleSignOn = true
	f.exec(`ALTER TABLE operation_logs ADD CONSTRAINT deny_login CHECK (action <> 'login' OR status <> 1) NOT VALID`)
	if failed := f.want(500, "POST", "login", loginBody, "", ""); failed.cookie != nil {
		t.Fatal("uncommitted session escaped")
	}
	f.check("SELECT count(*)=1 AND count(revoked_at)=0 FROM auth_sessions")
	f.check("SELECT count(*)=1 FROM refresh_tokens")
	f.exec("ALTER TABLE operation_logs DROP CONSTRAINT deny_login")
	second := f.want(200, "POST", "login", loginBody, "", "")
	f.want(401, "GET", "me", "", first.access(), "")
	f.check("SELECT count(*)=1 FROM auth_sessions WHERE revoked_reason='sso'")
	f.exec(`ALTER TABLE operation_logs ADD CONSTRAINT deny_refresh CHECK (action <> 'refresh' OR status <> 1) NOT VALID`)
	f.want(500, "POST", "refresh", "", "", second.cookie.Value)
	f.check("SELECT count(*)=2 AND count(used_at)=0 FROM refresh_tokens")
	f.exec("ALTER TABLE operation_logs DROP CONSTRAINT deny_refresh")
	next := f.want(200, "POST", "refresh", "", "", second.cookie.Value)
	f.exec("UPDATE users SET status=0")
	f.want(401, "GET", "me", "", next.access(), "")
	f.want(401, "POST", "login", loginBody, "", "")
	f.want(401, "POST", "refresh", "", "", next.cookie.Value)
	f.check("SELECT count(*)=1 FROM auth_sessions WHERE revoked_reason='invalid-refresh'")
	f.check("SELECT count(*)=1 FROM operation_logs WHERE action='invalid-refresh' AND category='security' AND status=1")
}

func TestCredentialRacePostgres(t *testing.T) {
	f := setup(t)
	f.member()
	calls := 0
	f.s.passwords = verifyFunc(func(plain, hash string) (password.LoginResult, error) {
		calls++
		if calls == 1 {
			f.exec(`UPDATE users SET username='renamed',password_hash='newer' WHERE id=1;
				INSERT INTO users(id,username,email,password_hash) VALUES(2,'member','other@example.org','different')`)
			return password.LoginResult{Valid: true, UpgradedHash: "obsolete"}, nil
		}
		if hash != "newer" {
			t.Error("retried against a different account")
		}
		return password.LoginResult{Valid: false}, nil
	})
	f.want(401, "POST", "login", loginBody, "", "")
	if calls != 2 {
		t.Fatal("unexpected verification count", calls)
	}
	f.check("SELECT password_hash='newer' AND last_login_at IS NULL FROM users WHERE id=1")
	f.check("SELECT NOT EXISTS(SELECT 1 FROM auth_sessions)")
	calls = 0
	f.s.passwords = verifyFunc(func(plain, hash string) (password.LoginResult, error) {
		calls++
		f.exec("UPDATE users SET password_hash=password_hash || 'x' WHERE id=2")
		return password.LoginResult{Valid: true, UpgradedHash: "obsolete"}, nil
	})
	f.want(401, "POST", "login", loginBody, "", "")
	if calls != 2 {
		t.Fatal("unbounded credential retry", calls)
	}
	f.check("SELECT password_hash='differentxx' AND last_login_at IS NULL FROM users WHERE id=2")
	f.check("SELECT NOT EXISTS(SELECT 1 FROM auth_sessions)")
}

func TestLoginUnavailablePostgres(t *testing.T) {
	f := setup(t)
	f.member()
	for _, raw := range []string{
		`{"username":"member","password":"ok","rememberMe":null}`,
		`{"username":"member","password":"ok","rememberMe":"true"}`,
		`{"username":"member","password":""}`, `{"password":"x"}`,
		`{"email":null,"username":"member","password":"ok"}`,
		`{"email":"member@example.org","username":"","password":"ok"}`,
		`{"email":"bad","username":"member","password":"ok"}`,
	} {
		f.want(400, "POST", "login", raw, "", "")
	}
	f.s.passwords = verifyFunc(func(plain, hash string) (password.LoginResult, error) {
		return password.LoginResult{}, password.ErrBusy
	})
	f.want(503, "POST", "login", loginBody, "", "")
	ip, _ := f.s.attemptKey("ip", "192.0.2.4")
	if n, err := f.s.cache.Redis().Exists(t.Context(), ip).Result(); err != nil || n != 0 || f.s.local.count(ip, false) != 0 {
		t.Fatal("capacity failure was charged to the caller")
	}
	offline, err := cache.New(cache.Options{Prefix: "go-web:auth:" + uuid.NewString(), Addr: "127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := offline.Close(); err != nil {
		t.Fatal(err)
	}
	f.s.cache = offline
	f.want(503, "POST", "login", loginBody, "", "")
	f.check("SELECT NOT EXISTS(SELECT 1 FROM login_logs) AND NOT EXISTS(SELECT 1 FROM auth_sessions)")
}
