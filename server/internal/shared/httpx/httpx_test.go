package httpx

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgconn"
)

func setup() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(Trace(), CORS([]string{"https://app.test"}), Recovery(nil, true))
	return r
}

func TestEnvelopeTraceAndStatus(t *testing.T) {
	r := setup()
	r.GET("/ok", func(c *gin.Context) { Success(c, 201, nil) })
	r.GET("/bad", func(c *gin.Context) {
		Error(c, &APIError{Code: 409, Message: "Conflict", Errors: []FieldError{{Field: "name", Message: "required"}}})
	})
	for _, tc := range []struct {
		path    string
		status  int
		success bool
	}{{"/ok", 201, true}, {"/bad?token=secret", 409, false}} {
		req := httptest.NewRequest("GET", tc.path, nil)
		req.Header.Set("X-Request-Id", "request-1")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Fatalf("status %d", w.Code)
		}
		var body map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body["success"] != tc.success || body["traceId"] != "request-1" || body["timestamp"] == "" {
			t.Fatalf("body %v", body)
		}
		if tc.success {
			if v, ok := body["data"]; !ok || v != nil {
				t.Fatalf("data %v", body)
			}
		} else {
			if body["path"] != "/bad" || strings.Contains(w.Body.String(), "secret") {
				t.Fatalf("body %v", body)
			}
		}
	}
}

func TestCORS(t *testing.T) {
	r := setup()
	r.GET("/ok", func(c *gin.Context) { Success(c, 200, nil) })
	for _, tc := range []struct {
		origin      string
		credentials bool
	}{{"https://app.test", true}, {"https://unknown.test", false}} {
		req := httptest.NewRequest("OPTIONS", "/ok", nil)
		req.Header.Set("Origin", tc.origin)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if tc.credentials && (w.Code != 204 || w.Header().Get("Access-Control-Allow-Credentials") != "true") {
			t.Fatalf("headers: %v", w.Header())
		}
		if !tc.credentials && w.Code != 403 {
			t.Fatalf("status %d", w.Code)
		}
	}
	r2 := gin.New()
	r2.Use(Trace(), CORS([]string{"*", "https://app.test"}))
	req := httptest.NewRequest("OPTIONS", "/", nil)
	req.Header.Set("Origin", "https://app.test")
	w := httptest.NewRecorder()
	r2.ServeHTTP(w, req)
	if w.Header().Get("Access-Control-Allow-Origin") != "*" || w.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Fatalf("wildcard headers: %v", w.Header())
	}
}

func TestBindAndErrors(t *testing.T) {
	r := setup()
	r.POST("/strict", func(c *gin.Context) {
		var input struct {
			Name string `json:"name"`
		}
		if !BindJSON(c, &input, true) {
			return
		}
		Success(c, 200, input)
	})
	for _, body := range []string{`{"name":"a","extra":1}`, `{"name":"a"}{}`, `null`, `[]`} {
		req := httptest.NewRequest("POST", "/strict", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != 400 {
			t.Fatalf("status %d, body %s", w.Code, w.Body.String())
		}
	}
	req := httptest.NewRequest("POST", "/strict", bytes.NewBufferString(`{"name":"a"}`))
	req.Header.Set("Content-Type", "application/jsonish")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 415 {
		t.Fatalf("unexpected MIME status %d", w.Code)
	}
	if mapped := FromError(errors.New("password=secret"), false); mapped.Message != "Internal server error" {
		t.Fatal(mapped)
	}
	if mapped := FromError(&pgconn.PgError{Code: "23505"}, false); mapped.Code != 409 {
		t.Fatal(mapped)
	}
	if _, err := ParseID("00012"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"0", "9223372036854775808", "abc", "12345678901234567890"} {
		if _, err := ParseID(id); err == nil {
			t.Fatal(id)
		}
	}
}

func TestErrorChainAndRecovery(t *testing.T) {
	r := setup()
	r.Use(Errors(nil, true))
	r.GET("/error", func(c *gin.Context) { _ = c.Error(&pgconn.PgError{Code: "57014"}) })
	r.GET("/panic", func(c *gin.Context) { panic("password=hidden") })
	for _, tc := range []struct {
		path    string
		status  int
		message string
	}{{"/error", 503, "Database operation timed out"}, {"/panic", 500, "Internal server error"}} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.message) || strings.Contains(w.Body.String(), "hidden") {
			t.Fatalf("%s: %d %s", tc.path, w.Code, w.Body.String())
		}
	}
}

func TestDownloadLogsOmitFileName(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	r := setup()
	r.Use(AccessLog(logger, "production"), Errors(logger, true))
	r.GET("/file/download/:fileName", func(c *gin.Context) {
		Fail(c, &APIError{Code: 404, Message: "File not found"})
	})
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/file/download/private-name.png", nil))
	if strings.Contains(logs.String(), "private-name") || strings.Count(logs.String(), "/file/download/:fileName") != 2 {
		t.Fatal(logs.String())
	}
}
