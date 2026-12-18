package health

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"go-web/server/internal/platform/snowflake"
)

func TestDependencyProbes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	up := func(context.Context) error { return nil }
	down := func(context.Context) error { return errors.New("private-host-value") }
	for _, tc := range []struct {
		name      string
		db, cache Check
		node      string
		code      int
	}{
		{"ready", up, up, "up", 200}, {"database", down, up, "up", 503}, {"redis", up, down, "up", 503}, {"snowflake", up, up, "down", 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := gin.New()
			New(tc.db, tc.cache, func() snowflake.Status { return snowflake.Status{Status: tc.node} }).Register(r.Group("/api"))
			for path, want := range map[string]int{"": tc.code, "/readiness": tc.code, "/liveness": 200, "/snowflake": 200} {
				res := httptest.NewRecorder()
				r.ServeHTTP(res, httptest.NewRequest("GET", "/api/health"+path, nil))
				var result struct {
					Success bool
					Data    Report
				}
				if res.Code != want || strings.Contains(res.Body.String(), "private-host-value") || json.Unmarshal(res.Body.Bytes(), &result) != nil || result.Success != (want == 200) {
					t.Fatal(path, res.Body)
				}
				switch path {
				case "/liveness":
					if result.Data.Status != "ok" {
						t.Fatal(res.Body)
					}
				case "/snowflake":
					if result.Data.Status != tc.node {
						t.Fatal(res.Body)
					}
				default:
					if (result.Data.Status == "healthy") != (want == 200) || result.Data.Services.Snowflake.Status != tc.node || result.Data.Version == "" || result.Data.Timestamp == "" || result.Data.Services.Database.Status == "" || result.Data.Services.Cache.Status == "" {
						t.Fatal(res.Body)
					}
				}
			}
		})
	}
}

func TestParallelAndCancelableCheck(t *testing.T) {
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	defer close(release)
	block := func(ctx context.Context) error { entered <- struct{}{}; <-release; return nil }
	svc := New(block, block, func() snowflake.Status { return snowflake.Status{Status: "up"} })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan Report, 1)
	go func() { result <- svc.Check(ctx) }()
	for range 2 {
		select {
		case <-entered:
		case <-time.After(time.Second):
			t.Fatal("checks did not start concurrently")
		}
	}
	cancel()
	select {
	case report := <-result:
		if report.Status != "unhealthy" {
			t.Fatal(report)
		}
	case <-time.After(time.Second):
		t.Fatal("caller cancellation ignored")
	}
}
