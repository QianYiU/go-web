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
	gin.SetMode(gin.TestMode)
	cfg, err := config.Parse(func(string) string { return "" })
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

func TestRouteInventory(t *testing.T) {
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
	expected := map[string]string{}
	for i, row := range rows[1:] {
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
			if slices.Contains([]string{"A1", "H1", "R1", "R3", "C1", "L1"}, task) {
				t.Errorf("batch 3 route missing: %s", k)
			}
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
	// During migration report pending domains without making the scaffold red.
	if len(missing) > 0 {
		t.Logf("missing routes:\n%s", strings.Join(missing, "\n"))
		if os.Getenv("GO_WEB_CONTRACT_STRICT") == "1" {
			t.Error("incomplete Nest route inventory")
		}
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
