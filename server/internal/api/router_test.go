package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"go-web/server/internal/platform/config"
)

func TestRouter(t *testing.T) {
	for _, tc := range []struct {
		name   string
		path   string
		dbErr  error
		checks int
		code   int
		body   string
	}{
		{
			name:   "ready",
			path:   "/api/ready",
			checks: 1,
			code:   http.StatusOK,
			body:   `{"status":0,"message":"","data":{"status":"ready"}}`,
		},
		{
			name:   "unavailable hides connection details",
			path:   "/api/ready",
			dbErr:  errors.New("connection to private-host failed"),
			checks: 1,
			code:   http.StatusServiceUnavailable,
			body:   `{"status":-1,"message":"database unavailable","data":null}`,
		},
		{
			name: "unknown route",
			path: "/api/missing",
			code: http.StatusNotFound,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checks := 0
			cfg, err := config.Parse(func(string) string { return "" })
			if err != nil {
				t.Fatal(err)
			}
			router, err := NewRouter(cfg, Dependencies{CheckDatabase: func(ctx context.Context) error {
				checks++
				if _, ok := ctx.Deadline(); !ok {
					t.Error("database check needs a deadline")
				}
				return tc.dbErr
			}})
			if err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if w.Code != tc.code || tc.body != "" && w.Body.String() != tc.body {
				t.Errorf("got %d %s, want %d %s", w.Code, w.Body, tc.code, tc.body)
			}
			if tc.code == http.StatusNotFound {
				var body map[string]any
				if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body["status"] != float64(-1) ||
					body["success"] != false || body["path"] != tc.path || body["message"] != "not found" ||
					body["traceId"] == "" || body["traceId"] != w.Header().Get("X-Trace-Id") {
					t.Errorf("unexpected error response %s", w.Body)
				}
			}
			if checks != tc.checks {
				t.Errorf("database checks = %d, want %d", checks, tc.checks)
			}
		})
	}
}
