package core

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"go-web/server/internal/db"
)

// Definition is the common, validated input for T1 writes and T3 scheduling.
// Set the HTTP defaults for omitted values before calling Validate.
type Definition struct {
	Name           string
	HandlerKey     string
	Parameters     json.RawMessage
	CronExpression string
	Timezone       string
	TimeoutMs      int32
}

const (
	QueueName               = "scheduled-task"
	ExecuteTask             = "execute"
	DispatchLock      int64 = 87451632026 // Reconciliation and dispatch share this key.
	DispatchInterval        = 5 * time.Second
	DispatchBatchSize       = 50
	ReconcileInterval       = 30 * time.Second
	LeaseGrace              = 30 * time.Second
	MaxOutputBytes          = 64 * 1024
	MaxStackLength          = 8 * 1024
)

type Trigger string

const (
	Manual    Trigger = "MANUAL"
	Scheduled Trigger = "SCHEDULED"
	Recovery  Trigger = "RECOVERY"
)

type Operation string

const (
	Upsert  Operation = "UPSERT"
	Remove  Operation = "REMOVE"
	Enqueue Operation = "ENQUEUE"
)

type DefinitionEvent struct {
	TaskID         int64  `json:"taskId,string"`
	Version        int32  `json:"version"`
	CronExpression string `json:"cronExpression,omitempty"`
	Timezone       string `json:"timezone,omitempty"`
}

// Job is stable across retries. Recovery reuses the original execution identity.
type Job struct {
	TaskID            int64   `json:"taskId,string"`
	DefinitionVersion int32   `json:"definitionVersion"`
	ExecutionKey      string  `json:"executionKey"`
	JobID             string  `json:"jobId"`
	RunID             int64   `json:"runId,string"`
	TriggerType       Trigger `json:"triggerType"`
	TriggeredBy       int64   `json:"triggeredBy,string,omitempty"`
	ScheduledAt       string  `json:"scheduledAt"`
}

type IDs interface{ NextID() (int64, error) }

// SessionLocks is implemented by store.Store. The callback must observe
// cancellation, including loss of the physical PostgreSQL connection.
type SessionLocks interface {
	WithSessionLock(context.Context, int64, func(context.Context) error) error
	TryWithSessionLock(context.Context, int64, func(context.Context) error) (bool, error)
}

// T2 implements these operations for T3. A missing lease is never permission
// to finish a run. Both heartbeat and finish must fence on the claim token.
type Claim struct {
	Run       db.ScheduledTaskRun
	Token     uuid.UUID
	TimeoutMs int32
}
type Outcome struct {
	Status                               string
	Output                               []byte
	ErrorMessage, ErrorStack, SkipReason string
}
type RunStore interface {
	Claim(context.Context, Job) (Claim, error)
	Heartbeat(context.Context, Claim) error
	Finish(context.Context, Claim, Outcome) error
	Skip(context.Context, Job, string) error
}
