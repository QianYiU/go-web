package definition

import (
	"encoding/json"
	"strconv"

	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/shared/httpx"
)

type Response struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	HandlerKey     string          `json:"handlerKey"`
	Parameters     json.RawMessage `json:"parameters"`
	CronExpression string          `json:"cronExpression"`
	Timezone       string          `json:"timezone"`
	Status         int32           `json:"status"`
	Version        int32           `json:"version"`
	TimeoutMs      int32           `json:"timeoutMs"`
	SyncStatus     string          `json:"syncStatus"`
	Description    pgtype.Text     `json:"description"`
	LastRunAt      *string         `json:"lastRunAt"`
	LastRunStatus  pgtype.Text     `json:"lastRunStatus"`
	NextRunAt      *string         `json:"nextRunAt"`
	CreatedBy      *string         `json:"createdBy"`
	UpdatedBy      *string         `json:"updatedBy"`
	CreatedAt      string          `json:"createdAt"`
	UpdatedAt      string          `json:"updatedAt"`
}

func toResponse(task db.ScheduledTask) Response {
	return Response{
		ID: strconv.FormatInt(task.ID, 10), Name: task.Name, HandlerKey: task.HandlerKey, Parameters: task.Parameters,
		CronExpression: task.CronExpression, Timezone: task.Timezone, Status: task.Status, Version: task.Version,
		TimeoutMs: task.TimeoutMs, SyncStatus: task.SyncStatus, Description: task.Description,
		LastRunAt: responseTime(task.LastRunAt), LastRunStatus: task.LastRunStatus, NextRunAt: responseTime(task.NextRunAt),
		CreatedBy: responseID(task.CreatedBy), UpdatedBy: responseID(task.UpdatedBy),
		CreatedAt: httpx.ISO(task.CreatedAt.Time), UpdatedAt: httpx.ISO(task.UpdatedAt.Time),
	}
}

func responseID(id pgtype.Int8) *string {
	if !id.Valid {
		return nil
	}
	s := strconv.FormatInt(id.Int64, 10)
	return &s
}

func responseTime(t pgtype.Timestamptz) *string {
	if !t.Valid {
		return nil
	}
	s := httpx.ISO(t.Time)
	return &s
}

type Query struct {
	httpx.PageRequest
	Keyword, HandlerKey string
	Status              pgtype.Int4
}

type Patch struct {
	Name, HandlerKey, CronExpression, Timezone, Description *string
	Parameters                                              json.RawMessage
	Status, TimeoutMs                                       *int32
	ExpectedVersion                                         int32
}

func valueOr[T any](value *T, fallback T) T {
	if value == nil {
		return fallback
	}
	return *value
}
