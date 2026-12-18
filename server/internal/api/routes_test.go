package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"go-web/server/internal/platform/cache"
	"go-web/server/internal/platform/config"
	"go-web/server/internal/shared/httpx"
)

type testLimiter struct {
	result           cache.RateLimitResult
	err              error
	calls            int
	bucket, identity string
	limit            int64
	window, block    time.Duration
}

func (l *testLimiter) Allow(_ context.Context, bucket, identity string, limit int64, window, block time.Duration) (cache.RateLimitResult, error) {
	l.calls++
	l.bucket, l.identity, l.limit, l.window, l.block = bucket, identity, limit, window, block
	return l.result, l.err
}

func TestDomainRoutePolicy(t *testing.T) {
	for _, tc := range []struct {
		name              string
		policy            Policy
		token             string
		blocked, offline  bool
		status, authCalls int
	}{
		{"public still limited", Policy{Public: true, PerMinute: 10}, "", false, false, 200, 0},
		{"blocked before auth", Policy{}, "valid", true, false, 429, 0},
		{"limiter failure", Policy{Public: true}, "", false, true, 503, 0},
		{"private by default", Policy{}, "", false, false, 401, 0},
		{"expired session", Policy{}, "expired", false, false, 401, 1},
		{"requires any role", Policy{Roles: []string{"editor", "admin"}}, "valid", false, false, 200, 1},
		{"role denied", Policy{Roles: []string{"editor"}}, "valid", false, false, 403, 1},
		{"all permissions", Policy{Permissions: []string{"read", "write"}}, "valid", false, false, 200, 1},
		{"super admin still needs permission", Policy{Permissions: []string{"read", "delete"}}, "valid", false, false, 403, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := config.Parse(func(string) string { return "" })
			if err != nil {
				t.Fatal(err)
			}
			cfg.HTTP.APIPrefix = "v2"
			l := &testLimiter{result: cache.RateLimitResult{Blocked: tc.blocked, RetryAfter: 1500 * time.Millisecond}}
			if tc.offline {
				l.err = errors.New("unavailable")
			}
			authCalls := 0
			deps := Dependencies{
				CheckDatabase: func(context.Context) error { return nil }, Limiter: l,
				Authenticate: func(ctx context.Context, token string) (Actor, error) {
					authCalls++
					if token != "valid" {
						return Actor{}, &httpx.APIError{Code: 401, Message: "Session revoked"}
					}
					return Actor{ID: 7, SessionID: "s", Roles: []string{"admin"}, Permissions: []string{"read", "write"}, IsSuperAdmin: true}, nil
				},
			}
			called := false
			router, err := NewRouter(cfg, deps, func(r *Routes) {
				r.Handle(http.MethodGet, "/sample/:id", tc.policy, func(c *gin.Context) {
					called = true
					actor, ok := CurrentActor(c)
					if ok == tc.policy.Public || ok && actor.ID != 7 {
						t.Error("unexpected actor")
					}
					httpx.Success(c, 200, nil)
				})
			})
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodGet, "/v2/sample/42?secret=value", nil)
			req.RemoteAddr = "192.0.2.5:3333"
			req.Header.Set("X-Forwarded-For", "192.0.2.77")
			req.Header.Set("X-Request-Id", "example")
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != tc.status || called != (tc.status == 200) || authCalls != tc.authCalls {
				t.Fatalf("got status=%d authCalls=%d called=%t body=%s", w.Code, authCalls, called, w.Body)
			}
			limit := tc.policy.PerMinute
			if limit == 0 {
				limit = 100
			}
			if l.calls != 1 || l.bucket != "GET:/v2/sample/:id" || l.identity != "192.0.2.5" || l.limit != limit || l.window != time.Minute || l.block != time.Minute {
				t.Errorf("unexpected limiter arguments %+v", l)
			}
			if tc.blocked && w.Header().Get("Retry-After") != "2" {
				t.Error("missing Retry-After")
			}
			var result map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result["traceId"] != "example" || result["success"] != (tc.status == 200) {
				t.Errorf("bad envelope %s", w.Body)
			}
		})
	}
}

func TestPreflightSkipsBusinessGuards(t *testing.T) {
	cfg, err := config.Parse(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	cfg.HTTP.CORSOrigins = []string{"https://ui.example"}
	router, err := NewRouter(cfg, Dependencies{CheckDatabase: func(context.Context) error { return nil }}, func(r *Routes) {
		r.Handle(http.MethodPost, "/example", Policy{}, func(c *gin.Context) { t.Fatal("unexpected call") })
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodOptions, "/api/example", nil)
	req.Header.Set("Origin", "https://ui.example")
	req.Header.Set("Access-Control-Request-Method", "POST")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != 204 || w.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Fatal(w.Code, w.Header())
	}
}

func TestProxyChainForLimiterAndHandler(t *testing.T) {
	cfg := config.Config{HTTP: config.HTTP{APIPrefix: "api", TrustedProxyCIDRs: []string{"127.0.0.1/32", "10.0.0.0/8"}}}
	l := new(testLimiter)
	router, err := NewRouter(cfg, Dependencies{CheckDatabase: func(context.Context) error { return nil }, Limiter: l}, func(r *Routes) {
		r.Handle("GET", "/ip", Policy{Public: true}, func(c *gin.Context) { c.String(200, c.ClientIP()) })
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ peer, forwarded, want string }{
		{"127.0.0.1", "", "127.0.0.1"},
		{"127.0.0.1", "192.0.2.1, 10.1.2.3", "192.0.2.1"},
		{"127.0.0.1", "192.0.2.1, 203.0.113.2", "203.0.113.2"},
		{"203.0.113.2", "192.0.2.1", "203.0.113.2"},
	} {
		req := httptest.NewRequest("GET", "/api/ip", nil)
		req.RemoteAddr = tc.peer + ":1234"
		req.Header.Set("X-Real-IP", "198.51.100.7")
		if tc.forwarded != "" {
			req.Header.Set("X-Forwarded-For", tc.forwarded)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != 200 || w.Body.String() != tc.want || l.identity != tc.want {
			t.Errorf("peer %s chain %q: limiter=%q handler=%q", tc.peer, tc.forwarded, l.identity, w.Body)
		}
	}
}

func TestEscapedRouteParameters(t *testing.T) {
	cfg := config.Config{HTTP: config.HTTP{APIPrefix: "api"}}
	router, err := NewRouter(cfg, Dependencies{CheckDatabase: func(context.Context) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	router.GET("/api/keys/:key", func(c *gin.Context) { c.String(200, "%s", c.Param("key")) })
	for encoded, want := range map[string]string{
		"a%2Fb": "a/b", "a%2fb": "a/b", "a+b%2Fc": "a+b/c", "%252F": "%2F", "%E7%94%B2%20%2B": "甲 +", "%25": "%",
	} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", "/api/keys/"+encoded, nil))
		if w.Code != 200 || w.Body.String() != want {
			t.Errorf("key %s: %d %q", encoded, w.Code, w.Body)
		}
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/api/keys/a/b", nil))
	if w.Code != 404 {
		t.Fatalf("literal slash changed path matching: %d", w.Code)
	}
}
