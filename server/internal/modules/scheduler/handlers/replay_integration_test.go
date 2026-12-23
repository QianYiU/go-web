package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"go-web/server/internal/api"
	"go-web/server/internal/modules/iam/account"
	"go-web/server/internal/modules/iam/auth"
	"go-web/server/internal/modules/scheduler/core"
	"go-web/server/internal/platform/cache"
	"go-web/server/internal/platform/config"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/password"
	"go-web/server/internal/shared/security"
)

func TestSessionRetentionPreservesRefreshReplayDetection(t *testing.T) {
	addr := os.Getenv("GO_WEB_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("GO_WEB_TEST_REDIS_ADDR is unset")
	}
	index, err := strconv.Atoi(os.Getenv("GO_WEB_TEST_REDIS_DB"))
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"fixed", "sliding"} {
		t.Run(mode, func(t *testing.T) {
			pool, service := sessionFixture(t, 3)
			prefix := "go-web:retention:" + uuid.NewString()
			redis, err := cache.New(cache.Options{
				Addr: addr, Password: os.Getenv("GO_WEB_TEST_REDIS_PASSWORD"),
				DB: index, Prefix: prefix,
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				defer redis.Close()
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				var keys []string
				scan := redis.Redis().Scan(ctx, 0, prefix+":*", 100).Iterator()
				for scan.Next(ctx) {
					keys = append(keys, scan.Val())
				}
				if err := scan.Err(); err != nil {
					t.Error(err)
				}
				if len(keys) > 0 {
					if err := redis.Redis().Del(ctx, keys...).Err(); err != nil {
						t.Error(err)
					}
				}
			})
			hasher := password.NewHasher(password.WriteModeLegacy)
			hash, err := hasher.Hash(t.Context(), "valid retention test password")
			if err != nil {
				t.Fatal(err)
			}
			execSQL(t, pool, "UPDATE users SET password_hash=$1 WHERE id=1", hash)

			ids := fixtureIDs(1000)
			writer := auditwrite.New(service.store, &ids)
			policy := security.New(service.store, writer)
			accounts := account.New(service.store, &ids, hasher, writer)
			cfg := config.Config{
				HTTP: config.HTTP{APIPrefix: "api"},
				JWT: config.JWT{
					Secret:        "retention-test-access-secret-local",
					RefreshSecret: "retention-test-refresh-secret-local",
					ExpiresIn:     15 * time.Minute, RefreshExpiresIn: 7 * 24 * time.Hour, RefreshMode: mode,
				},
			}
			authService := auth.New(cfg, service.store, accounts, policy, hasher, writer, &ids, redis)
			router, err := api.NewRouter(cfg, api.Dependencies{
				CheckDatabase: pool.Ping, Limiter: redis, Authenticate: authService.Authenticate, Audit: writer,
			}, authService.Register)
			if err != nil {
				t.Fatal(err)
			}
			original := authRequest(t, router, "login", `{"username":"member","password":"valid retention test password"}`, nil, http.StatusOK)
			first := authRequest(t, router, "refresh", "", original, http.StatusOK)

			execSQL(t, pool, `UPDATE refresh_tokens SET expires_at=now()-interval '90 days',
				used_at=now()-interval '91 days' WHERE session_id <> $1 AND used_at IS NOT NULL`, expiredSession)

			result := execute[sessionCleanupResult](t, service, t.Context(), taskClaim(core.CleanupSessions, `{"dryRun":false}`, 5000))
			if result.DeletedSessions != 1 || result.DeletedTokens != 3 {
				t.Fatalf("cleanup alongside active session = %+v", result)
			}
			assertCount(t, pool, 2, "SELECT count(*) FROM refresh_tokens")
			second := authRequest(t, router, "refresh", "", first, http.StatusOK)
			authRequest(t, router, "refresh", "", original, http.StatusUnauthorized)
			assertCount(t, pool, 1, "SELECT count(*) FROM auth_sessions WHERE revoked_reason='refresh-replay'")
			authRequest(t, router, "refresh", "", second, http.StatusUnauthorized)
		})
	}
}

func authRequest(t *testing.T, router http.Handler, action, body string, cookie *http.Cookie, status int) *http.Cookie {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/auth/"+action, strings.NewReader(body))
	r.RemoteAddr = "192.0.2.4:5678"
	r.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	if w.Code != status {
		t.Fatalf("%s: got HTTP %d, want %d", action, w.Code, status)
	}
	if status != http.StatusOK {
		return nil
	}
	var response struct {
		Data struct {
			AccessToken string `json:"accessToken"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response.Data.AccessToken == "" {
		t.Fatalf("%s: missing access token (%v)", action, err)
	}
	for _, setCookie := range w.Result().Cookies() {
		if setCookie.Name == "refreshToken" && setCookie.Value != "" {
			return setCookie
		}
	}
	t.Fatalf("%s: missing refresh cookie", action)
	return nil
}
