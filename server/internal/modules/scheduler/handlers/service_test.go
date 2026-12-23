package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"go-web/server/internal/db"
	"go-web/server/internal/modules/scheduler/core"
	"go-web/server/internal/platform/health"
	"go-web/server/internal/platform/snowflake"
	"go-web/server/internal/shared/httpx"
)

func taskClaim(handler, params string, timeout int32) core.Claim {
	return core.Claim{TimeoutMs: timeout, Run: db.ScheduledTaskRun{
		ID: 17, TaskID: pgtype.Int8{Int64: 21, Valid: true},
		HandlerKey: handler, Parameters: []byte(params), TriggerType: string(core.Scheduled),
	}}
}

func execute[T any](t *testing.T, service *Service, ctx context.Context, claim core.Claim) T {
	t.Helper()
	raw, err := service.Execute(ctx, claim)
	if err != nil {
		t.Fatal(err)
	}
	var result T
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatalf("decode output %s: %v", raw, err)
	}
	return result
}

func execSQL(t *testing.T, pool *pgxpool.Pool, query string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func assertCount(t *testing.T, pool *pgxpool.Pool, wanted int, query string, args ...any) {
	t.Helper()
	var count int
	if err := pool.QueryRow(t.Context(), query, args...).Scan(&count); err != nil || count != wanted {
		t.Fatalf("%s: count = %d, want %d (error %v)", query, count, wanted, err)
	}
}

func TestHealthHandlerReportsProbeStatus(t *testing.T) {
	up := func(context.Context) error { return nil }
	down := func(context.Context) error { return errors.New("cache connection refused") }
	status := func() snowflake.Status { return snowflake.Status{Status: "up"} }

	for _, tc := range []struct {
		name                string
		cache               health.Check
		status, cacheStatus string
	}{
		{"available", up, "healthy", "up"},
		{"cache unavailable", down, "unhealthy", "down"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := New(nil, health.New(up, tc.cache, status), nil, nil)
			claim := taskClaim(core.HealthCheck, "{}", 5000)
			var report health.Report
			if tc.status == "unhealthy" {
				raw, err := service.Execute(t.Context(), claim)
				var apiErr *httpx.APIError
				if !errors.As(err, &apiErr) || apiErr.Code != http.StatusServiceUnavailable || raw != nil {
					t.Fatalf("unhealthy execution = %s, %v", raw, err)
				}
				var ok bool
				report, ok = apiErr.Data.(health.Report)
				if !ok {
					t.Fatalf("dependency failure omitted the health report: %+v", apiErr)
				}
			} else {
				report = execute[health.Report](t, service, t.Context(), claim)
			}
			if report.Status != tc.status || report.Services.Database.Status != "up" ||
				report.Services.Cache.Status != tc.cacheStatus || report.Services.Snowflake.Status != "up" ||
				report.Timestamp == "" || report.Version == "" {
				t.Fatalf("health report = %+v", report)
			}
		})
	}
}

func TestHealthHandlerPropagatesCancellationAndDeadline(t *testing.T) {
	for _, tc := range []struct {
		name       string
		deadline   time.Duration
		taskBudget int32
		expected   error
	}{
		{"caller canceled", 0, 5000, context.Canceled},
		{"caller deadline", 100 * time.Millisecond, 5000, context.DeadlineExceeded},
		{"task deadline", time.Second, 100, context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			started, finished := make(chan struct{}, 2), make(chan struct{}, 2)
			probe := func(ctx context.Context) error {
				started <- struct{}{}
				<-ctx.Done()
				finished <- struct{}{}
				return ctx.Err()
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.deadline != 0 {
				var stop context.CancelFunc
				ctx, stop = context.WithTimeout(ctx, tc.deadline)
				defer stop()
			}
			if tc.expected == context.Canceled {
				go func() {
					<-started
					<-started
					cancel()
				}()
			}
			service := New(nil, health.New(probe, probe, func() snowflake.Status { return snowflake.Status{Status: "up"} }), nil, nil)
			raw, err := service.Execute(ctx, taskClaim(core.HealthCheck, "{}", tc.taskBudget))
			if !errors.Is(err, tc.expected) || raw != nil {
				t.Fatalf("health execution = %s, %v", raw, err)
			}
			for i := 0; i < cap(finished); i++ {
				select {
				case <-finished:
				case <-time.After(time.Second):
					t.Fatal("health probe did not observe cancellation")
				}
			}
		})
	}
}

func TestExecuteValidatesSnapshot(t *testing.T) {
	service := New(nil, nil, nil, nil)
	for _, claim := range []core.Claim{
		taskClaim("unknown", "{}", 5000),
		taskClaim(core.HealthCheck, "null", 5000),
		taskClaim(core.HealthCheck, `{"unexpected":true}`, 5000),
		taskClaim(core.HealthCheck, "{}", 0),
		taskClaim(core.CleanupLogs, `{"retentionDays":179}`, 5000),
		taskClaim(core.CleanupSessions, `{"tokenBatchSize":501}`, 5000),
	} {
		if raw, err := service.Execute(t.Context(), claim); err == nil || raw != nil {
			t.Fatalf("accepted snapshot %+v, returned %s (%v)", claim.Run, raw, err)
		}
	}
}
