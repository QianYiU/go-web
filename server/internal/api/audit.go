package api

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/httpx"
)

// Only mutations annotated in the compatibility contract are audited.
// Security successes are already recorded atomically by the service.
func operationFor(method, path string) (module, action string, ordinary bool) {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	module = parts[0]
	switch method {
	case "POST":
		action = "create"
	case "PUT":
		action = "update"
	case "DELETE":
		action = "delete"
	default:
		return "", "", false
	}
	switch module {
	case "auth":
		switch path {
		case "/auth/login", "/auth/refresh", "/auth/logout":
			action = parts[1]
		case "/auth/register", "/auth/signup":
			action = "register"
		case "/auth/me":
			action = "update-profile"
		case "/auth/password":
			action = "change-password"
		default:
			return "", "", false
		}
	case "role":
		if path == "/role/:id/access" {
			action = "assign-access"
		}
	case "users":
		if path == "/users/:id/password" {
			action = "reset-password"
		}
	case "online-user":
		module, action = "auth", "kickout"
	case "scheduled-task":
		ordinary = true
		switch path {
		case "/scheduled-task/preview":
			return "", "", false
		case "/scheduled-task/:id/run":
			action = "run"
		case "/scheduled-task/:id/status":
			action = "change-status"
		}
	case "scheduled-task-run":
		ordinary = true
		if path == "/scheduled-task-run/clean" {
			action = "clean"
		}
	case "permission", "department", "sys-config", "menu":
	case "position", "notice":
		ordinary = true
	case "dictionary":
		if len(parts) < 2 {
			return "", "", false
		}
		ordinary = true
		action += "-" + parts[1]
	case "login-log", "operation-log":
		if strings.HasSuffix(path, "/clean") {
			action = "clean"
		}
	default:
		return "", "", false
	}
	return
}

func (r *Routes) audited(method, path string, handler gin.HandlerFunc) gin.HandlerFunc {
	module, action, ordinary := operationFor(method, path)
	if r.audit == nil || module == "" {
		return handler
	}
	return func(c *gin.Context) {
		started := time.Now()
		meta := httpx.TrackOperation(c, ordinary)
		handler(c)
		success := c.Errors.Last() == nil && c.Writer.Status() < 400
		if success && !ordinary {
			return
		}
		actor, _ := CurrentActor(c)
		category := "security"
		if ordinary {
			category = "operation"
		}
		var errorName string
		if !success {
			errorName = meta.ErrorName(c)
		}
		r.audit.Operation(c.Request.Context(), auditwrite.Operation{
			User:   auditwrite.Identity{ID: actor.ID, Username: actor.Username},
			Module: module, Action: action, Category: category, Method: method, URL: c.Request.URL.Path,
			IP: c.ClientIP(), UserAgent: c.Request.UserAgent(), BodyKeys: meta.BodyKeys,
			QueryKeys: slices.Sorted(maps.Keys(c.Request.URL.Query())), Success: success, SuccessInTransaction: !ordinary,
			Returned: meta.Returned, ResultID: meta.ResultID, ErrorName: errorName, Duration: time.Since(started),
		})
	}
}
