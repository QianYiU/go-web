package run

import (
	"encoding/json"
	"strconv"

	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/shared/httpx"
)

type Response struct {
	ID                string          `json:"id"`
	TaskID            *string         `json:"taskId"`
	TaskName          string          `json:"taskName"`
	HandlerKey        string          `json:"handlerKey"`
	Parameters        json.RawMessage `json:"parameters"`
	TriggerType       string          `json:"triggerType"`
	Status            string          `json:"status"`
	ExecutionKey      string          `json:"executionKey"`
	DefinitionVersion int32           `json:"definitionVersion"`
	AttemptCount      int32           `json:"attemptCount"`
	ScheduledAt       *string         `json:"scheduledAt"`
	StartedAt         *string         `json:"startedAt"`
	FinishedAt        *string         `json:"finishedAt"`
	DurationMs        pgtype.Int4     `json:"durationMs"`
	BullJobID         pgtype.Text     `json:"bullJobId"`
	Output            json.RawMessage `json:"output"`
	ErrorMessage      pgtype.Text     `json:"errorMessage"`
	ErrorStack        pgtype.Text     `json:"errorStack"`
	SkipReason        pgtype.Text     `json:"skipReason"`
	TriggeredBy       *string         `json:"triggeredBy"`
	CreatedAt         string          `json:"createdAt"`
}

func ToResponse(run db.ScheduledTaskRun) Response {
	return Response{
		ID: strconv.FormatInt(run.ID, 10), TaskID: responseID(run.TaskID), TaskName: run.TaskName,
		HandlerKey: run.HandlerKey, Parameters: run.Parameters, TriggerType: run.TriggerType, Status: run.Status,
		ExecutionKey: run.ExecutionKey, DefinitionVersion: run.DefinitionVersion, AttemptCount: run.AttemptCount,
		ScheduledAt: responseTime(run.ScheduledAt), StartedAt: responseTime(run.StartedAt), FinishedAt: responseTime(run.FinishedAt),
		DurationMs: run.DurationMs, BullJobID: run.BullJobID, Output: run.Output, ErrorMessage: run.ErrorMessage,
		ErrorStack: run.ErrorStack, SkipReason: run.SkipReason, TriggeredBy: responseID(run.TriggeredBy),
		CreatedAt: httpx.ISO(run.CreatedAt.Time),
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
