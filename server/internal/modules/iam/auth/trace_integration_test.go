package auth

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go-web/server/internal/platform/cache"
	"go-web/server/internal/shared/password"
)

func TestLoginCounterCleanupLogsRequestTracePostgres(t *testing.T) {
	f := setup(t)
	f.member()
	offline, err := cache.New(cache.Options{Prefix: "go-web:auth:offline", Addr: "127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := offline.Close(); err != nil {
		t.Fatal(err)
	}
	f.s.passwords = verifyFunc(func(_, _ string) (password.LoginResult, error) {
		// Initial rate-limit checks have succeeded. The counter clear after
		// the database commit now encounters an unavailable cache.
		f.s.cache = offline
		return password.LoginResult{Valid: true}, nil
	})

	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	r := httptest.NewRequest(http.MethodPost, "/v2/auth/login", strings.NewReader(loginBody))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Trace-Id", "login-request-41")
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, r)
	if w.Code != http.StatusOK || w.Header().Get("X-Trace-Id") != "login-request-41" {
		t.Fatalf("unexpected login status or trace: %d %q", w.Code, w.Header().Get("X-Trace-Id"))
	}
	var entry map[string]any
	if err := json.Unmarshal(logs.Bytes(), &entry); err != nil {
		t.Fatal(err)
	}
	if entry["msg"] != "login attempt counter could not be cleared" || entry["traceId"] != "login-request-41" {
		t.Fatalf("unexpected cleanup warning: %v", entry)
	}
	if len(entry) != 4 {
		t.Fatalf("unexpected fields in cleanup warning: %v", entry)
	}
}
