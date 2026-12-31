package httpx

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"go-web/server/internal/platform/config"
	"go-web/server/internal/platform/logging"
)

func TestAccessLogPage(t *testing.T) {
	dir := t.TempDir()
	logger, err := logging.New(config.Logging{Directory: dir})
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.Use(Trace(), AccessLog(logger, "production"))
	r.GET("/api/users", func(c *gin.Context) {
		page, err := ParsePage(c.Request.URL.Query())
		if err != nil {
			t.Fatal(err)
		}
		Success(c, 200, NewPage(page, 11, []string{"private-user"}))
	})
	req := httptest.NewRequest("GET", "/api/users?page=2&pageSize=10&keyword=private-name&token=private-token&private-key=1", nil)
	req.Header.Set("X-Request-Id", "page-trace")
	req.Header.Set("Authorization", "Bearer private-header")
	req.Header.Set("Cookie", "refreshToken=private-cookie")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	raw, err := os.ReadFile(filepath.Join(dir, "combined.log"))
	if err != nil {
		t.Fatal(err)
	}
	var entry struct {
		TraceID    string
		Status     int
		DurationMs *float64
		Request    struct{ Query map[string]any }
		Response   struct {
			Bytes   int
			Success bool
			Data    map[string]int
		}
	}
	if err := json.Unmarshal(raw, &entry); err != nil {
		t.Fatal(err)
	}
	q, resp := entry.Request.Query, entry.Response
	if bytes.Contains(raw, []byte("private")) || entry.TraceID != "page-trace" || entry.Status != 200 || entry.DurationMs == nil ||
		q["page"] != float64(2) || q["pageSize"] != float64(10) || q["keyword"] != "[redacted]" || q["omittedFields"] != float64(2) ||
		!resp.Success || resp.Bytes != w.Body.Len() || resp.Data["page"] != 2 || resp.Data["total"] != 11 || resp.Data["count"] != 1 {
		t.Fatalf("unexpected access log %s", raw)
	}
	if !strings.Contains(w.Body.String(), "private-user") {
		t.Fatal("client response was modified")
	}
}

func TestAccessLogBodyAndAudit(t *testing.T) {
	var logs bytes.Buffer
	r := gin.New()
	r.Use(Trace(), AccessLog(slog.New(slog.NewJSONHandler(&logs, nil)), "production"))
	r.PUT("/users/:id", func(c *gin.Context) {
		meta := TrackOperation(c, true)
		var input map[string]any
		if !BindJSON(c, &input, true) || input["password"] != "private-password" {
			t.Fatal("binding changed")
		}
		type Profile struct {
			ID     string `json:"id"`
			Status int    `json:"status"`
			Email  string `json:"email"`
		}
		Success(c, 200, struct{ Profile }{Profile{c.Param("id"), 1, "private-email"}})
		if meta.ResultID != c.Param("id") || !slices.Contains(meta.BodyKeys, "private-key") {
			t.Fatal("operation audit changed")
		}
	})
	for _, padding := range []string{"", strings.Repeat("x", 16<<10)} {
		logs.Reset()
		req := httptest.NewRequest("PUT", "/users/9007199254740993", strings.NewReader(`{"password":"private-password","verificationCode":"private-code","status":0,"deptId":"9007199254740994","private-key":"`+padding+`","parameters":{"token":"private-nested"}}`))
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
		r.ServeHTTP(httptest.NewRecorder(), req)
		got := logs.String()
		if strings.Contains(got, "private") || !strings.Contains(got, `"path":"/users/:id"`) ||
			strings.Count(got, `"id":"9007199254740993"`) != 2 || !strings.Contains(got, `"status":1`) {
			t.Fatal(got)
		}
		if padding == "" && (strings.Count(got, `"status":0`) != 2 || !strings.Contains(got, `"deptId":"9007199254740994"`) || !strings.Contains(got, `"parameters":"[redacted]"`)) {
			t.Fatal(got)
		}
		if padding != "" && !strings.Contains(got, `"bodyOmitted":"too large"`) {
			t.Fatal(got)
		}
	}
}

func TestAccessLogErrorsAndStreams(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	r := gin.New()
	r.Use(Trace(), AccessLog(logger, "production"), Recovery(logger, true), CORS([]string{"*"}), Errors(logger, true))
	r.GET("/auth/me", func(c *gin.Context) {
		Fail(c, &APIError{Code: 401, Message: "Invalid or expired access token", Cause: errors.New("private-cause")})
	})
	r.GET("/online-user/:sessionId", func(c *gin.Context) {
		Error(c, &APIError{Code: 400, Message: "invalid IANA timezone: private-zone",
			Errors: []FieldError{{Field: "page", Message: "private-detail"}, {Field: "private-key"}}, Data: "private-data"})
	})
	r.GET("/file/download/:fileName", func(c *gin.Context) {
		c.Header("Content-Disposition", "attachment; filename=private-file.json")
		c.Data(200, "application/json", []byte(`{"page":123,"secret":"private-data"}`))
	})
	r.GET("/sys-config/key/:key", func(c *gin.Context) { panic("private-panic") })
	r.POST("/auth/refresh", func(c *gin.Context) {
		Error(c, &APIError{Code: 401, Message: "Missing refresh token"})
	})
	r.POST("/auth/login", func(c *gin.Context) {
		Success(c, 200, struct {
			AccessToken string `json:"accessToken"`
		}{"private-token"})
	})
	r.NoRoute(func(c *gin.Context) { Error(c, &APIError{Code: 404}) })
	for _, tc := range []struct {
		method, path, want string
		status             int
	}{
		{"GET", "/auth/me", `"reason":"Invalid or expired access token"`, 401},
		{"GET", "/online-user/private-id", `"invalidFields":["page"]`, 400},
		{"GET", "/file/download/private-file.json", `"contentType":"application/json"`, 200},
		{"GET", "/sys-config/key/private-key", `"reason":"Internal Server Error"`, 500},
		{"POST", "/auth/refresh", `"reason":"Missing refresh token"`, 401},
		{"POST", "/auth/login", `"data":"[redacted]"`, 200},
		{"GET", "/private-path", `"path":"[unmatched]"`, 404},
		{"OPTIONS", "/auth/me", `"bytes":0`, 204},
	} {
		t.Run(tc.path, func(t *testing.T) {
			logs.Reset()
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.Header.Set("Origin", "https://app.test")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			got := logs.String()
			last := strings.Split(strings.TrimSpace(got), "\n")
			if w.Code != tc.status || strings.Contains(got, "private") || strings.Contains(got, `"page":123`) ||
				!strings.Contains(last[len(last)-1], tc.want) {
				t.Fatalf("status %d logs %s", w.Code, got)
			}
		})
	}
}

func TestDevelopmentAccessLogDetails(t *testing.T) {
	dir := t.TempDir()
	logger, err := logging.New(config.Logging{Directory: dir})
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.Use(Trace(), AccessLog(logger, "development"))
	r.POST("/api/menu/:id", func(c *gin.Context) {
		meta := TrackOperation(c, false)
		var obj map[string]json.RawMessage
		if !BindJSON(c, &obj, false) || !slices.Contains(meta.BodyKeys, "password") {
			t.Fatal("JSON binding or operation audit changed")
		}
		Success(c, 200, obj)
	})
	padding := strings.Repeat("x", 17<<10)
	body := `{"password":"hide-pw","text":"` + padding + `","big":9007199254740993,"nullable":null,
		"children":[{"children":[{"children":[{"children":[{"title":"leaf","api_key":"hide-key","refreshToken":"hide-token"}]}]}]}]}`
	req := httptest.NewRequest("POST", "/api/menu/42?tag=a&tag=b&search="+padding+"&verificationCode=hide-code", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer hide-header")
	req.Header.Set("Cookie", "refreshToken=hide-cookie")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	raw, err := os.ReadFile(filepath.Join(dir, "combined.log"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(raw)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "hide-token") || !json.Valid(raw) ||
		strings.Contains(got, "hide-") || strings.Contains(got, "[truncated]") ||
		strings.Count(got, padding) != 3 || !strings.Contains(got, `"tag":["a","b"]`) ||
		!strings.Contains(got, `"params":{"id":"42"}`) {
		t.Fatalf("unexpected client status %d or access log (length %d)", w.Code, len(raw))
	}
	for _, want := range []string{`"title":"leaf"`, `"big":9007199254740993`, `"nullable":null`, `"api_key":"******"`} {
		if strings.Count(got, want) != 2 {
			t.Errorf("missing %s in request or response", want)
		}
	}
}

func TestDevelopmentAccessLogPrivateRoutes(t *testing.T) {
	var logs bytes.Buffer
	r := gin.New()
	r.Use(Trace(), AccessLog(slog.New(slog.NewJSONHandler(&logs, nil)), "development"))
	r.GET("/sys-config/key/:key", func(c *gin.Context) {
		Success(c, 200, gin.H{"key": c.Param("key"), "value": "hidden-value", "type": "string"})
	})
	r.GET("/online-user/:sessionId", func(c *gin.Context) {
		Error(c, &APIError{Code: 400, Message: "Validation failed", Errors: []FieldError{
			{Field: "page", Message: "Invalid page number"}, {Field: "hidden-field", Message: "Unknown field"},
		}})
	})
	r.GET("/file/download/:fileName", func(c *gin.Context) {
		if _, wrapped := c.Writer.(*developmentWriter); wrapped {
			t.Fatal("wrapped download stream")
		}
		c.Data(200, "application/json", []byte(`{"document":"hidden-file"}`))
	})
	r.GET("/file/page", func(c *gin.Context) {
		Success(c, 200, []gin.H{{"originalName": "hidden-name", "fileName": "hidden-file", "url": "/file/download/hidden-file", "size": 42}})
	})
	r.GET("/auth/me", func(c *gin.Context) {
		Success(c, 200, gin.H{"email": "hidden-contact", "phone": "hidden-phone", "lastLoginIp": "hidden-ip", "roles": []string{"editor"}})
	})
	for _, tc := range []struct{ path, want string }{
		{"/sys-config/key/hidden-key", `"type":"string"`},
		{"/online-user/hidden-session", `"message":"Invalid page number"`},
		{"/file/download/hidden-name", `"contentType":"application/json"`},
		{"/file/page", `"size":42`},
		{"/auth/me", `"roles":["editor"]`},
	} {
		logs.Reset()
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", tc.path, nil))
		if !strings.Contains(logs.String(), tc.want) || strings.Contains(logs.String(), "hidden-") {
			t.Errorf("unexpected log for %s: %s", tc.path, logs.String())
		}
	}
}
