// Package api assembles the shared HTTP middleware and domain routes.
package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/gin-gonic/gin"

	"go-web/server/internal/platform/config"
	"go-web/server/internal/platform/health"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/httpx"
)

type Dependencies struct {
	CheckDatabase func(context.Context) error
	Logger        *slog.Logger
	Limiter       Limiter
	Authenticate  Authenticate
	Health        *health.Service
	Audit         *auditwrite.Writer
}

// A domain supplies its Register method at the composition root. Only Routes
// knows how to install guards, so forgetting a policy never opens a route.
type Register func(*Routes)

func NewRouter(cfg config.Config, deps Dependencies, modules ...Register) (*gin.Engine, error) {
	if deps.CheckDatabase == nil || cfg.HTTP.APIPrefix == "" {
		return nil, errors.New("router requires a database check and API prefix")
	}
	r := gin.New()
	r.RemoteIPHeaders = []string{"X-Forwarded-For"}
	// Match before decoding so a %2F inside a key is one parameter.
	// Gin's built-in query decoding would also turn literal '+' into spaces.
	r.UseEscapedPath = true
	r.UnescapePathValues = false
	if err := r.SetTrustedProxies(cfg.HTTP.TrustedProxyCIDRs); err != nil {
		return nil, err
	}
	production := cfg.Environment == "production"
	r.Use(httpx.Trace(), httpx.AccessLog(deps.Logger, cfg.Environment), httpx.Recovery(deps.Logger, production),
		httpx.CORS(cfg.HTTP.CORSOrigins), httpx.Errors(deps.Logger, production), decodePathParams)
	r.NoRoute(func(c *gin.Context) {
		httpx.Error(c, &httpx.APIError{Code: http.StatusNotFound, Message: "not found"})
	})

	group := r.Group("/" + cfg.HTTP.APIPrefix)
	registerReady(group, deps.CheckDatabase)
	if deps.Health != nil {
		deps.Health.Register(group)
	}
	routes := &Routes{group: group, limiter: deps.Limiter, authenticate: deps.Authenticate, audit: deps.Audit}
	for _, register := range modules {
		register(routes)
	}
	return r, nil
}

func decodePathParams(c *gin.Context) {
	for i, param := range c.Params {
		value, err := url.PathUnescape(param.Value)
		if err != nil {
			httpx.Error(c, &httpx.APIError{Code: http.StatusBadRequest, Message: "Invalid path parameter"})
			return
		}
		c.Params[i].Value = value
	}
}

// The Go-only database probe retains its legacy envelope.
func registerReady(group *gin.RouterGroup, checkDatabase func(context.Context) error) {
	type response struct {
		Status  int    `json:"status"`
		Message string `json:"message"`
		Data    any    `json:"data"`
	}
	group.GET("/ready", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		if err := checkDatabase(ctx); err != nil {
			c.JSON(http.StatusServiceUnavailable, response{Status: -1, Message: "database unavailable"})
			return
		}
		c.JSON(http.StatusOK, response{Data: gin.H{"status": "ready"}})
	})
}
