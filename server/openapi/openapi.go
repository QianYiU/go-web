// Package openapi serves the checked-in API contract and a local Swagger UI.
package openapi

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/goccy/go-yaml"
)

//go:embed document.json
var document []byte

//go:embed ui/swagger-ui-bundle.js.gz
var script []byte

//go:embed ui/swagger-ui.css.gz
var css []byte

//go:embed ui/index.html
var index []byte

//go:embed ui/init.js
var initScript []byte

// Register adds the public documentation endpoints when enabled. The document
// uses the configured API prefix and version, while the docs live at the root.
func Register(r *gin.Engine, enabled bool, prefix, version string) error {
	if !enabled {
		return nil
	}
	spec, err := documentFor(prefix, version)
	if err != nil {
		return fmt.Errorf("prepare OpenAPI document: %w", err)
	}
	yamlSpec, err := yaml.JSONToYAML(spec)
	if err != nil {
		return fmt.Errorf("encode OpenAPI YAML: %w", err)
	}
	bundle, err := uncompress(script)
	if err != nil {
		return fmt.Errorf("load Swagger UI script: %w", err)
	}
	style, err := uncompress(css)
	if err != nil {
		return fmt.Errorf("load Swagger UI stylesheet: %w", err)
	}

	ui := serve("text/html; charset=utf-8", index)
	docs := []struct {
		path    string
		handler gin.HandlerFunc
	}{
		{"/api-docs", func(c *gin.Context) {
			c.Header("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
			ui(c)
		}},
		{"/api-docs-json", serve("application/json; charset=utf-8", spec)},
		{"/api-docs-yaml", serve("application/yaml; charset=utf-8", yamlSpec)},
		{"/api-docs/swagger-ui-bundle.js", serve("text/javascript; charset=utf-8", bundle)},
		{"/api-docs/swagger-ui.css", serve("text/css; charset=utf-8", style)},
		{"/api-docs/init.js", serve("text/javascript; charset=utf-8", initScript)},
	}
	for _, existing := range r.Routes() {
		for _, route := range docs {
			if existing.Method == http.MethodGet && existing.Path == route.path {
				return fmt.Errorf("Swagger route %s conflicts with an existing GET route", route.path)
			}
		}
	}
	for _, route := range docs {
		r.GET(route.path, route.handler)
	}
	return nil
}

func documentFor(prefix, version string) ([]byte, error) {
	var spec struct {
		OpenAPI string `json:"openapi"`
		Info    struct {
			Title   string `json:"title"`
			Version string `json:"version"`
		} `json:"info"`
		Servers    []server        `json:"servers"`
		Tags       json.RawMessage `json:"tags"`
		Paths      json.RawMessage `json:"paths"`
		Components json.RawMessage `json:"components"`
	}
	if err := json.Unmarshal(document, &spec); err != nil {
		return nil, err
	}
	spec.Info.Version = version
	spec.Servers = []server{{URL: "/" + strings.Trim(prefix, "/")}}
	return json.Marshal(spec)
}

type server struct {
	URL string `json:"url"`
}

func serve(contentType string, data []byte) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Data(http.StatusOK, contentType, data)
	}
}

func uncompress(data []byte) ([]byte, error) {
	r, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}
