// Package contract compares the running Gin registration with the Nest baseline.
// A registered method/path alone is not evidence of business compatibility.
package contract

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"go-web/server/internal/app"
	"go-web/server/internal/platform/config"
)

func router(t *testing.T) *gin.Engine {
	t.Helper()
	return routerWithConfig(t, map[string]string{"SWAGGER_ENABLED": "false"})
}

func routerWithConfig(t *testing.T, env map[string]string) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	cfg, err := config.Parse(func(key string) string { return env[key] })
	if err != nil {
		t.Fatal(err)
	}
	r, err := new(app.App).Router(cfg, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func key(method, route string) string {
	return strings.ToUpper(method) + " " + path.Clean("/"+route)
}

func readInventory(t *testing.T) [][]string {
	t.Helper()
	f, err := os.Open("routes.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	reader := csv.NewReader(f)
	reader.FieldsPerRecord = 7
	rows, err := reader.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 102 || strings.Join(rows[0], ",") != "task,method,path,access,request,status,response" {
		t.Fatal("expected the 101-route Nest baseline and its header")
	}
	return rows[1:]
}

func TestRouteInventory(t *testing.T) {
	expected := map[string]string{}
	for i, row := range readInventory(t) {
		k := key(row[1], row[2])
		if expected[k] != "" || slices.Contains(row, "") || !strings.HasPrefix(row[2], "/api") {
			t.Fatalf("duplicate or invalid row %d: %v", i+2, row)
		}
		expected[k] = row[0]
	}
	actual := map[string]bool{}
	var extra, missing []string
	for _, r := range router(t).Routes() {
		k := key(r.Method, r.Path)
		actual[k] = true
		if k != "GET /api/ready" && expected[k] == "" {
			extra = append(extra, k)
		}
	}
	for k, task := range expected {
		if !actual[k] {
			missing = append(missing, task+" "+k)
		}
	}
	slices.Sort(extra)
	slices.Sort(missing)
	t.Logf("Nest route matches %d/%d, pending %d, unexpected %d. Go-only GET /api/ready tracked separately.", len(expected)-len(missing), len(expected), len(missing), len(extra))
	if len(extra) > 0 {
		t.Errorf("unexpected routes: %v", extra)
	}
	if !actual["GET /api/ready"] || !actual["GET /api/health"] {
		t.Error("existing probes must stay registered")
	}
	if len(missing) > 0 {
		t.Errorf("missing routes:\n%s", strings.Join(missing, "\n"))
	}
}

// Cases compare exact JSON values except for top-level dynamic fields, which
// must exist as non-empty strings. Credentials are injected by tests, never stored.
func TestHTTPExamples(t *testing.T) {
	var cases []struct {
		Name, Method, Path, Body string
		Headers                  map[string]string
		Status                   int
		JSON                     map[string]any
		Dynamic                  []string
	}
	raw, err := os.ReadFile("examples.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("invalid examples: %v", err)
	}
	r := router(t)
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			req := httptest.NewRequest(tc.Method, tc.Path, strings.NewReader(tc.Body))
			for k, v := range tc.Headers {
				req.Header.Set(k, v)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.Status {
				t.Fatalf("status %d, want %d", w.Code, tc.Status)
			}
			var got map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if trace, ok := got["traceId"]; ok && trace != w.Header().Get("X-Trace-Id") {
				t.Error("body and response header trace IDs differ")
			}
			for _, k := range tc.Dynamic {
				v, ok := got[k].(string)
				if !ok || v == "" {
					t.Errorf("missing dynamic field %q", k)
				}
				if k == "timestamp" {
					if _, err := time.Parse("2006-01-02T15:04:05.000Z", v); err != nil {
						t.Errorf("expected UTC timestamp with milliseconds: %v", err)
					}
				}
				delete(got, k)
			}
			if !reflect.DeepEqual(got, tc.JSON) {
				t.Errorf("got %v, want %v", got, tc.JSON)
			}
		})
	}
}
