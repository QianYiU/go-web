// Package health provides unthrottled liveness and dependency probes.
package health

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"go-web/server/internal/platform/cache"
	"go-web/server/internal/platform/snowflake"
	"go-web/server/internal/shared/httpx"
)

// Version follows the reference application manifest and can be overridden at build time.
var Version = "0.0.1"

type Check func(context.Context) error

type Service struct {
	start     time.Time
	db, cache Check
	status    func() snowflake.Status
}

type Dependency struct {
	Status       string `json:"status"`
	ResponseTime *int64 `json:"responseTime,omitempty"`
	Error        string `json:"error,omitempty"`
}

type Report struct {
	Status    string `json:"status"`
	Version   string `json:"version"`
	Uptime    int64  `json:"uptime"`
	Timestamp string `json:"timestamp"`
	Services  struct {
		Database  Dependency       `json:"database"`
		Cache     Dependency       `json:"cache"`
		Snowflake snowflake.Status `json:"snowflake"`
	} `json:"services"`
}

func New(db, cache Check, status func() snowflake.Status) *Service {
	return &Service{time.Now(), db, cache, status}
}

// Each probe must read its own write. Expiration bounds leftover keys even
// if a client disconnects after SET.
func Redis(client *cache.Client) Check {
	return func(ctx context.Context) error {
		id := uuid.NewString()
		if err := client.Set(ctx, "health", id, id, 10*time.Second); err != nil {
			return err
		}
		var value string
		if err := client.Get(ctx, "health", id, &value); err != nil {
			return err
		}
		if value != id {
			return errors.New("Redis operation failed")
		}
		return nil
	}
}

func check(ctx context.Context, fn Check, message string) <-chan Dependency {
	result := make(chan Dependency, 1)
	go func() {
		start := time.Now()
		if fn == nil || fn(ctx) != nil || ctx.Err() != nil {
			result <- Dependency{Status: "down", Error: message}
			return
		}
		ms := time.Since(start).Milliseconds()
		result <- Dependency{Status: "up", ResponseTime: &ms}
	}()
	return result
}

// Check uses the caller's deadline for scheduled checks and caps HTTP probes
// at two seconds. Both pgx and go-redis receive the same cancellation signal.
func (s *Service) Check(ctx context.Context) Report {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	database := check(ctx, s.db, "Database unavailable")
	cache := check(ctx, s.cache, "Redis unavailable")
	var report Report
	report.Services.Snowflake = s.status()
	for database != nil || cache != nil {
		select {
		case report.Services.Database = <-database:
			database = nil
		case report.Services.Cache = <-cache:
			cache = nil
		case <-ctx.Done():
			if database != nil {
				report.Services.Database = Dependency{Status: "down", Error: "Database unavailable"}
			}
			if cache != nil {
				report.Services.Cache = Dependency{Status: "down", Error: "Redis unavailable"}
			}
			database, cache = nil, nil
		}
	}
	report.Status = "healthy"
	if report.Services.Database.Status != "up" || report.Services.Cache.Status != "up" || report.Services.Snowflake.Status != "up" {
		report.Status = "unhealthy"
	}
	report.Version = Version
	report.Uptime = time.Since(s.start).Milliseconds()
	report.Timestamp = httpx.ISO(time.Now())
	return report
}

func (s *Service) Register(group *gin.RouterGroup) {
	aggregate := func(c *gin.Context) {
		report := s.Check(c.Request.Context())
		if report.Status != "healthy" {
			httpx.Error(c, &httpx.APIError{Code: http.StatusServiceUnavailable, Message: "Application dependencies are unavailable", Data: report})
			return
		}
		httpx.Success(c, http.StatusOK, report)
	}
	group.GET("/health", aggregate)
	group.GET("/health/readiness", aggregate)
	group.GET("/health/liveness", func(c *gin.Context) {
		httpx.Success(c, http.StatusOK, gin.H{"status": "ok", "timestamp": httpx.ISO(time.Now())})
	})
	group.GET("/health/snowflake", func(c *gin.Context) { httpx.Success(c, http.StatusOK, s.status()) })
}
