// Package admintest exercises administrative endpoints against a migrated
// PostgreSQL schema, real authorization policy and injected test sessions.
package admintest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"go-web/server/internal/api"
	"go-web/server/internal/platform/cache"
	"go-web/server/internal/platform/config"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/security"
	"go-web/server/internal/testutil"
)

type Fixture struct {
	Pool   *pgxpool.Pool
	router http.Handler
}

type sequence struct{ atomic.Int64 }

func (s *sequence) NextID() (int64, error) { return 9007199254740992 + s.Add(1), nil }

type limiter struct{}

func (limiter) Allow(context.Context, string, string, int64, time.Duration, time.Duration) (cache.RateLimitResult, error) {
	return cache.RateLimitResult{}, nil
}

func New[T interface{ Register(*api.Routes) }](t *testing.T, constructor func(*store.Store, *security.Policy, auditwrite.IDSource) T) *Fixture {
	t.Helper()
	pool := testutil.NewPostgres(t)
	_, err := pool.Exec(t.Context(), `
		INSERT INTO users(id,email,username,password_hash) VALUES
			(1,'owner@example.com','owner','test'),(2,'manager@example.com','manager','test'),(3,'reader@example.com','reader','test');
		INSERT INTO auth_sessions(id,user_id,expires_at,expiration_mode) VALUES
			('00000000-0000-4000-8000-000000000001',1,now()+interval '1 day','fixed'),
			('00000000-0000-4000-8000-000000000002',2,now()+interval '1 day','fixed'),
			('00000000-0000-4000-8000-000000000003',3,now()+interval '1 day','fixed');
		INSERT INTO roles(id,name,code,system_key) VALUES (1,'owner','owner','super_admin'),(2,'manager','manager',NULL);
		INSERT INTO user_roles(user_id,role_id) VALUES (1,1),(2,2);
		INSERT INTO permissions(id,name,code,is_system)
		SELECT n, code, code, true FROM unnest(ARRAY[
			'role:view','role:create','role:update','role:delete','role:assign-access',
			'permission:view','permission:create','permission:update','permission:delete',
			'dept:view','dept:create','dept:update','dept:delete',
			'position:view','position:create','position:update','position:delete'
		]) WITH ORDINALITY AS p(code,n);
		INSERT INTO role_permissions(role_id,permission_id) SELECT r.id,p.id FROM roles r CROSS JOIN permissions p;
		INSERT INTO menus(id,parent_id,name,code,type) VALUES (1,NULL,'root','root',0),(2,1,'leaf','leaf',2);
	`)
	if err != nil {
		t.Fatal(err)
	}
	s := store.New(pool)
	ids := new(sequence)
	writer := auditwrite.New(s, ids)
	policy := security.New(s, writer)
	m := constructor(s, policy, ids)
	auth := func(ctx context.Context, token string) (security.Actor, error) {
		id := map[string]int64{"owner": 1, "manager": 2, "reader": 3}[token]
		return policy.Current(ctx, id, "00000000-0000-4000-8000-00000000000"+strconv.FormatInt(id, 10))
	}
	cfg := config.Config{HTTP: config.HTTP{APIPrefix: "api"}}
	router, err := api.NewRouter(cfg, api.Dependencies{CheckDatabase: pool.Ping, Authenticate: auth, Limiter: limiter{}, Audit: writer}, m.Register)
	if err != nil {
		t.Fatal(err)
	}
	f := &Fixture{Pool: pool, router: router}
	for _, route := range router.Routes() {
		if route.Path == "/api/ready" || strings.HasPrefix(route.Path, "/api/health") {
			continue
		}
		path := strings.ReplaceAll(strings.TrimPrefix(route.Path, "/api"), ":id", "1")
		f.Do(t, "reader", route.Method, path, "{}", 403)
	}
	return f
}

func (f *Fixture) request(token, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api"+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	f.router.ServeHTTP(res, req)
	return res
}

func (f *Fixture) Do(t *testing.T, token, method, path, body string, status int) any {
	t.Helper()
	res := f.request(token, method, path, body)
	var envelope struct {
		Success bool
		Data    any
	}
	if res.Code != status || json.Unmarshal(res.Body.Bytes(), &envelope) != nil || envelope.Success != (status < 400) {
		t.Fatalf("%s %s want %d got %d %s", method, path, status, res.Code, res.Body.String())
	}
	if method == "DELETE" && status == 200 && envelope.Data != nil {
		t.Fatal("delete must return null")
	}
	return envelope.Data
}

// Competing moves must commit exactly one edge, even when both parents are
// valid at the time the two requests start.
func (f *Fixture) OpposingMoves(t *testing.T, path, a, b string) {
	t.Helper()
	start := make(chan struct{})
	status := make(chan int, 2)
	move := func(id, parent string) {
		<-start
		status <- f.request("owner", "PUT", path+"/"+id, `{"parentId":"`+parent+`"}`).Code
	}
	go move(a, b)
	go move(b, a)
	close(start)
	codes := []int{<-status, <-status}
	slices.Sort(codes)
	if !slices.Equal(codes, []int{200, 400}) {
		t.Fatalf("concurrent opposing moves %v", codes)
	}
	left := f.Do(t, "owner", "GET", path+"/"+a, "", 200).(map[string]any)
	right := f.Do(t, "owner", "GET", path+"/"+b, "", 200).(map[string]any)
	if !(left["parentId"] == b && right["parentId"] == nil || left["parentId"] == nil && right["parentId"] == a) {
		t.Fatalf("invalid committed hierarchy %v %v", left, right)
	}
}
