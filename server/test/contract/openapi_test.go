package contract

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/goccy/go-yaml"

	"go-web/server/internal/app"
	"go-web/server/internal/platform/config"
)

func get(r *gin.Engine, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	return w
}

func TestSwaggerRoutes(t *testing.T) {
	enabled := routerWithConfig(t, map[string]string{"SWAGGER_ENABLED": "true", "API_PREFIX": "v1"})
	disabled := router(t)
	documentRoutes := []struct {
		path, contentType, snippet string
	}{
		{"/api-docs", "text/html", `src="/api-docs/init.js"`},
		{"/api-docs-json", "application/json", `"url":"/v1"`},
		{"/api-docs-yaml", "application/yaml", "url: /v1"},
		{"/api-docs/init.js", "text/javascript", `url: "/api-docs-json"`},
		{"/api-docs/swagger-ui-bundle.js", "text/javascript", "SwaggerUIBundle"},
		{"/api-docs/swagger-ui.css", "text/css", ".swagger-ui"},
	}
	for _, tc := range documentRoutes {
		t.Run(tc.path, func(t *testing.T) {
			w := get(enabled, tc.path)
			if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), tc.contentType) ||
				!strings.Contains(w.Body.String(), tc.snippet) {
				t.Fatalf("enabled response: status %d, Content-Type %q, size %d", w.Code, w.Header().Get("Content-Type"), w.Body.Len())
			}
			if w = get(disabled, tc.path); w.Code != http.StatusNotFound {
				t.Errorf("disabled route returned %d", w.Code)
			}
		})
	}
	if w := get(enabled, "/v1/api-docs"); w.Code != http.StatusNotFound {
		t.Errorf("Swagger UI under nondefault API prefix returned %d", w.Code)
	}
	yamlJSON, err := yaml.YAMLToJSON(get(enabled, "/api-docs-yaml").Body.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	var fromJSON, fromYAML any
	if err := json.Unmarshal(yamlJSON, &fromYAML); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(get(enabled, "/api-docs-json").Body.Bytes(), &fromJSON); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fromJSON, fromYAML) {
		t.Fatal("YAML and JSON do not describe the same API")
	}
}

func TestSwaggerRouteConflict(t *testing.T) {
	cfg, err := config.Parse(func(key string) string {
		if key == "API_PREFIX" {
			return "api-docs"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = new(app.App).Router(cfg, func(context.Context) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "Swagger route /api-docs conflicts") {
		t.Fatalf("expected an actionable route collision error, got %v", err)
	}
	cfg.HTTP.SwaggerEnabled = false
	if _, err := new(app.App).Router(cfg, func(context.Context) error { return nil }); err != nil {
		t.Fatalf("an otherwise valid API prefix must work with Swagger disabled: %v", err)
	}
}

func TestOpenAPIInventory(t *testing.T) {
	type parameter struct {
		Location string `json:"in"`
		Name     string `json:"name"`
		Required bool   `json:"required"`
		Schema   json.RawMessage
	}
	type operation struct {
		ID          string             `json:"operationId"`
		Summary     string             `json:"summary"`
		Permissions []string           `json:"x-permissions"`
		Security    []map[string][]any `json:"security"`
		Deprecated  bool               `json:"deprecated"`
		Body        *struct {
			Required bool                       `json:"required"`
			Content  map[string]json.RawMessage `json:"content"`
		} `json:"requestBody"`
		Parameters []parameter
		Responses  map[string]json.RawMessage
	}
	var spec struct {
		Paths      map[string]map[string]operation
		Components map[string]map[string]json.RawMessage
	}
	w := get(routerWithConfig(t, map[string]string{"SWAGGER_ENABLED": "true"}), "/api-docs-json")
	if w.Code != http.StatusOK {
		t.Fatalf("OpenAPI returned %d", w.Code)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &spec); err != nil {
		t.Fatal(err)
	}
	count := 0
	ids := make(map[string]bool)
	for _, operations := range spec.Paths {
		count += len(operations)
	}
	if count != 100 {
		t.Errorf("OpenAPI contains %d operations, want 100", count)
	}
	ginParameter := regexp.MustCompile(`:([a-zA-Z]+)`)
	for _, row := range readInventory(t) {
		_, method, apiPath, access, request, status := row[0], row[1], row[2], row[3], row[4], row[5]
		if apiPath == "/api" {
			continue
		}
		path := ginParameter.ReplaceAllString(strings.TrimPrefix(apiPath, "/api"), `{${1}}`)
		t.Run(method+" "+path, func(t *testing.T) {
			op, ok := spec.Paths[path][strings.ToLower(method)]
			if !ok {
				t.Fatal("missing operation")
			}
			if op.ID == "" || ids[op.ID] || op.Summary == "" || op.Security == nil {
				t.Fatalf("missing or duplicate operation metadata for %q", op.ID)
			}
			ids[op.ID] = true
			if len(op.Responses[status]) == 0 {
				t.Errorf("missing response status %s", status)
			}
			for code := range op.Responses {
				number, err := strconv.Atoi(code)
				if err != nil || number < 200 || number > 599 {
					t.Errorf("invalid response status %q", code)
				}
				if number >= 200 && number < 300 && code != status {
					t.Errorf("unexpected success status %s", code)
				}
			}
			if op.Deprecated != (status == "410") {
				t.Error("deprecated marker differs from route inventory")
			}
			var wantPermissions []string
			if strings.Contains(access, ":") {
				wantPermissions = []string{access}
			}
			if !slices.Equal(op.Permissions, wantPermissions) {
				t.Errorf("permissions %v, want %v", op.Permissions, wantPermissions)
			}
			var wantSecurity []map[string][]any
			switch apiPath {
			case "/api/auth/refresh":
				wantSecurity = []map[string][]any{{"refreshToken": {}}}
			case "/api/auth/logout":
				wantSecurity = []map[string][]any{{"refreshToken": {}}, {"bearerAuth": {}}, {}}
			default:
				wantSecurity = []map[string][]any{}
				if access != "public" {
					wantSecurity = append(wantSecurity, map[string][]any{"bearerAuth": {}})
				}
			}
			if !reflect.DeepEqual(op.Security, wantSecurity) {
				t.Errorf("security %v, want %v", op.Security, wantSecurity)
			}
			for _, match := range ginParameter.FindAllStringSubmatch(apiPath, -1) {
				if !slices.ContainsFunc(op.Parameters, func(p parameter) bool {
					return p.Location == "path" && p.Name == match[1] && p.Required && len(p.Schema) > 0
				}) {
					t.Errorf("missing required path parameter %s", match[1])
				}
			}
			switch {
			case strings.HasPrefix(request, "?"):
				hasQuery := false
				for _, p := range op.Parameters {
					hasQuery = hasQuery || p.Location == "query" && len(p.Schema) > 0
				}
				if !hasQuery {
					t.Error("missing query parameters")
				}
			case strings.HasPrefix(request, "multipart:"):
				if op.Body == nil || !op.Body.Required || len(op.Body.Content["multipart/form-data"]) == 0 {
					t.Error("missing typed multipart body")
				}
			case strings.HasSuffix(request, "Schema"):
				if op.Body == nil || !op.Body.Required || len(op.Body.Content["application/json"]) == 0 {
					t.Error("missing typed JSON body")
				}
			}
		})
	}

	for _, match := range regexp.MustCompile(`"\$ref":"([^"]+)"`).FindAllStringSubmatch(w.Body.String(), -1) {
		parts := strings.Split(match[1], "/")
		if len(parts) != 4 || parts[0] != "#" || parts[1] != "components" || len(spec.Components[parts[2]][parts[3]]) == 0 {
			t.Errorf("unresolved component reference %q", match[1])
		}
	}
}
