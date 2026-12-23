package worker

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/hibiken/asynq"

	"go-web/server/internal/modules/scheduler/core"
)

func TestDeliveryIdentity(t *testing.T) {
	at := time.UnixMilli(1767225600000).UTC()
	key, err := core.ScheduledKey(10, 2, at)
	check(t, err)
	job := core.Job{TaskID: 10, RunID: 20, DefinitionVersion: 2, ExecutionKey: key, JobID: core.JobID(key),
		TriggerType: core.Scheduled, ScheduledAt: at.Format(time.RFC3339Nano)}
	if !validJob(job) {
		t.Fatal("valid scheduled job rejected")
	}
	job.TriggerType = core.Recovery
	if !validJob(job) {
		t.Fatal("recovery must preserve the original identity")
	}
	for _, mutate := range []func(*core.Job){
		func(j *core.Job) { j.ScheduledAt = "" },
		func(j *core.Job) { j.ScheduledAt = at.Add(time.Millisecond).Format(time.RFC3339Nano) },
		func(j *core.Job) { j.DefinitionVersion++ },
		func(j *core.Job) { j.JobID += "x" },
		func(j *core.Job) { j.TriggerType = core.Manual },
		func(j *core.Job) { j.TriggerType = "UNKNOWN" },
	} {
		bad := job
		mutate(&bad)
		if validJob(bad) {
			t.Errorf("accepted inconsistent delivery %+v", bad)
		}
	}
	data, err := json.Marshal(job)
	check(t, err)
	w := Worker{queue: "test:" + core.QueueName}
	if err = w.process(t.Context(), asynq.NewTask(core.ExecuteTask, data)); !errors.Is(err, asynq.SkipRetry) {
		t.Fatal("task from another namespace must be rejected")
	}
}

func TestHandlerDiagnostics(t *testing.T) {
	for _, failure := range []executeFunc{
		func(context.Context, core.Claim) (json.RawMessage, error) {
			return nil, errors.New("SQL: SELECT 'secret'")
		},
		func(context.Context, core.Claim) (json.RawMessage, error) { panic("secret") },
	} {
		w := Worker{executor: failure}
		result := w.invoke(t.Context(), core.Claim{})
		if result.Status != "FAILED" || (result.ErrorMessage != "Scheduled task handler failed" && result.ErrorMessage != "Scheduled task handler panicked") || result.ErrorStack != "" {
			t.Fatal("raw diagnostic leaked")
		}
	}
}
