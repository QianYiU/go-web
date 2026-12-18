package api

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"go-web/server/internal/platform/cache"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/shared/security"
)

type Actor = security.Actor

type Authenticate func(ctx context.Context, token string) (Actor, error)

type Limiter interface {
	Allow(ctx context.Context, bucket, identity string, limit int64, window, block time.Duration) (cache.RateLimitResult, error)
}

type Policy struct {
	Public      bool
	Roles       []string // any
	Permissions []string // all
	PerMinute   int64    // zero uses the application default
}

type Routes struct {
	group        *gin.RouterGroup
	limiter      Limiter
	authenticate Authenticate
	audit        *auditwrite.Writer
}

const actorKey = "api.actor"

func CurrentActor(c *gin.Context) (Actor, bool) {
	value, _ := c.Get(actorKey)
	actor, ok := value.(Actor)
	return actor, ok
}

func (r *Routes) Handle(method, path string, policy Policy, handler gin.HandlerFunc) {
	if policy.Public && (len(policy.Roles) != 0 || len(policy.Permissions) != 0) {
		panic("public route cannot require roles or permissions")
	}
	if policy.PerMinute < 0 || handler == nil {
		panic("invalid route policy or handler")
	}
	if policy.PerMinute == 0 {
		policy.PerMinute = 100
	}
	r.group.Handle(method, path, r.limit(policy.PerMinute), r.authorize(policy), r.audited(method, path, handler))
}

func (r *Routes) limit(perMinute int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		unavailable := &httpx.APIError{Code: http.StatusServiceUnavailable, Message: "Rate limiting is temporarily unavailable"}
		if r.limiter == nil {
			httpx.Error(c, unavailable)
			return
		}
		// Use the route pattern, never the resource ID or a raw query string.
		bucket := c.Request.Method + ":" + c.FullPath()
		result, err := r.limiter.Allow(c.Request.Context(), bucket, c.ClientIP(), perMinute, time.Minute, time.Minute)
		if err != nil {
			httpx.Error(c, unavailable)
			return
		}
		if result.Blocked {
			seconds := max(1, int((result.RetryAfter+time.Second-1)/time.Second))
			c.Header("Retry-After", strconv.Itoa(seconds))
			httpx.Error(c, &httpx.APIError{Code: http.StatusTooManyRequests, Message: "Too many requests"})
			return
		}
		c.Next()
	}
}

func (r *Routes) authorize(p Policy) gin.HandlerFunc {
	return func(c *gin.Context) {
		if p.Public {
			c.Next()
			return
		}
		token, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		if !ok || token == "" || strings.ContainsAny(token, " \t") {
			httpx.Error(c, &httpx.APIError{Code: http.StatusUnauthorized, Message: "Missing authentication token"})
			return
		}
		if r.authenticate == nil {
			httpx.Error(c, &httpx.APIError{Code: http.StatusServiceUnavailable, Message: "Authentication unavailable"})
			return
		}
		actor, err := r.authenticate(c.Request.Context(), token)
		if err != nil {
			_ = c.Error(err)
			c.Abort()
			return
		}
		if actor.ID <= 0 || actor.SessionID == "" {
			httpx.Error(c, &httpx.APIError{Code: http.StatusUnauthorized, Message: "Invalid or revoked session"})
			return
		}
		if len(p.Roles) > 0 && !slices.ContainsFunc(p.Roles, func(role string) bool { return slices.Contains(actor.Roles, role) }) {
			httpx.Error(c, &httpx.APIError{Code: http.StatusForbidden, Message: "Insufficient role permissions"})
			return
		}
		for _, permission := range p.Permissions {
			if !slices.Contains(actor.Permissions, permission) {
				httpx.Error(c, &httpx.APIError{Code: http.StatusForbidden, Message: "Insufficient permissions"})
				return
			}
		}
		c.Set(actorKey, actor)
		c.Next()
	}
}
