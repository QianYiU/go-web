// Package handlers executes the built-in scheduled tasks against their persisted snapshots.
package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"go-web/server/internal/modules/audit"
	"go-web/server/internal/modules/scheduler/core"
	"go-web/server/internal/modules/scheduler/run"
	"go-web/server/internal/platform/health"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/httpx"
)

type Service struct {
	store  *store.Store
	health *health.Service
	runs   *run.Service
	logs   *audit.Service
}

func New(s *store.Store, h *health.Service, runs *run.Service, logs *audit.Service) *Service {
	return &Service{store: s, health: h, runs: runs, logs: logs}
}

type parameters struct {
	RetentionDays    int32 `json:"retentionDays"`
	DryRun           bool  `json:"dryRun"`
	BatchSize        int32 `json:"batchSize"`
	TokenBatchSize   int32 `json:"tokenBatchSize"`
	SessionBatchSize int32 `json:"sessionBatchSize"`
	MaxBatches       int   `json:"maxBatches"`
}

type runCleanupResult struct {
	DeletedCount  int64 `json:"deletedCount"`
	RetentionDays int32 `json:"retentionDays"`
}

func (s *Service) Execute(ctx context.Context, claim core.Claim) (json.RawMessage, error) {
	if claim.TimeoutMs <= 0 {
		return nil, errors.New("scheduled task requires a positive time budget")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(claim.TimeoutMs)*time.Millisecond)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	record := claim.Run
	raw, err := core.Parameters(record.HandlerKey, record.Parameters)
	if err != nil {
		return nil, err
	}
	var options parameters
	if err := json.Unmarshal(raw, &options); err != nil {
		return nil, err
	}

	var output any
	switch record.HandlerKey {
	case core.HealthCheck:
		report := s.health.Check(ctx)
		if report.Status != "healthy" {
			err = &httpx.APIError{Code: http.StatusServiceUnavailable, Message: "Application dependencies are unavailable", Data: report}
		}
		output = report
	case core.CleanupRuns:
		deadline, _ := ctx.Deadline()
		var count int64
		count, err = s.runs.DeleteOlderThan(ctx, options.RetentionDays, time.Until(deadline))
		output = runCleanupResult{DeletedCount: count, RetentionDays: options.RetentionDays}
	case core.CleanupSessions:
		output, err = s.cleanupSessions(ctx, options)
	case core.CleanupLogs:
		output, err = s.logs.CleanScheduled(ctx, audit.CleanupOptions{
			RetentionDays: int(options.RetentionDays), BatchSize: options.BatchSize,
			MaxBatches: options.MaxBatches, Execute: !options.DryRun,
		}, audit.ScheduledCleanup{
			TaskID: record.TaskID.Int64, RunID: record.ID, InitiatorID: record.TriggeredBy.Int64,
			Manual: record.TriggerType == string(core.Manual),
		})
	default:
		return nil, errors.New("scheduled task handler has no implementation")
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	return json.Marshal(output)
}
