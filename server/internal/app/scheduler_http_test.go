package app_test

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"go-web/server/internal/modules/scheduler/core"
)

func (a *liveAPI) scheduler(pool *pgxpool.Pool) {
	a.t.Helper()
	const path = "/scheduled-task"
	const runs = "/scheduled-task-run"
	ctx := a.t.Context()

	if data := a.ok("GET "+path+"/handlers", "", "").([]any); len(data) != 4 {
		a.t.Fatalf("unexpected handler registry: %v", data)
	}
	preview := a.ok("POST "+path+"/preview", "", `{"cronExpression":"*/15 * * * * *","timezone":"Asia/Singapore"}`).(map[string]any)
	if len(preview["nextRuns"].([]any)) != 5 {
		a.t.Fatalf("unexpected Cron preview: %v", preview)
	}
	a.call("POST "+path+"/preview", "", `{"cronExpression":"* * * * *","timezone":"Mars/City"}`, http.StatusBadRequest)
	a.call("POST "+path, "", `{"name":"invalid","handlerKey":"unknown","cronExpression":"0 3 * * *","timezone":"UTC"}`, http.StatusBadRequest)
	task := a.ok("POST "+path, "", `{"name":"Batch four scheduler","handlerKey":"system.health-check","cronExpression":"0 3 * * *","timezone":"UTC","status":1}`).(map[string]any)
	id := task["id"].(string)
	taskID, err := strconv.ParseInt(id, 10, 64)
	if err != nil || taskID <= 0 || task["version"] != float64(1) || task["syncStatus"] != "PENDING" {
		a.t.Fatalf("unexpected definition: %v (%v)", task, err)
	}
	page := a.ok("GET "+path+"?handlerKey=system.health-check&status=1&keyword=Batch%20four%20scheduler", "", "").(map[string]any)
	if page["total"] != float64(1) || page["list"].([]any)[0].(map[string]any)["id"] != id {
		a.t.Fatalf("unexpected definition page: %v", page)
	}
	if find := a.ok("GET "+path+"/:id", id, "").(map[string]any); find["id"] != id || find["name"] != task["name"] {
		a.t.Fatalf("unexpected definition details: %v", find)
	}
	updated := a.ok("PUT "+path+"/:id", id, `{"name":"Updated scheduler","expectedVersion":1}`).(map[string]any)
	if updated["version"] != float64(2) || updated["name"] != "Updated scheduler" {
		a.t.Fatalf("unexpected version or name after update: %v", updated)
	}
	a.call("PUT "+path+"/:id", id, `{"expectedVersion":1}`, http.StatusConflict)
	disabled := a.ok("PUT "+path+"/:id/status", id, `{"status":0,"expectedVersion":2}`).(map[string]any)
	if disabled["version"] != float64(3) || disabled["status"] != float64(0) {
		a.t.Fatalf("unexpected version or status after disable: %v", disabled)
	}

	a.call("POST "+path+"/:id/run", id, "", http.StatusBadRequest)
	a.idempotencyKey = uuid.NewString()
	defer func() { a.idempotencyKey = "" }()
	record := a.ok("POST "+path+"/:id/run", id, "").(map[string]any)
	runID := record["id"].(string)
	jobKey := record["executionKey"].(string)
	if record["taskId"] != id || record["taskName"] != "Updated scheduler" || record["status"] != "QUEUED" ||
		record["triggerType"] != "MANUAL" || record["definitionVersion"] != float64(3) || record["bullJobId"] != core.JobID(jobKey) {
		a.t.Fatalf("unexpected manual execution snapshot: %v", record)
	}
	var payload []byte
	err = pool.QueryRow(ctx, "SELECT payload FROM scheduled_task_outbox WHERE task_id=$1 AND operation='ENQUEUE'", taskID).Scan(&payload)
	var job core.Job
	if err != nil || json.Unmarshal(payload, &job) != nil || strconv.FormatInt(job.RunID, 10) != runID || job.JobID != core.JobID(jobKey) {
		a.t.Fatalf("execution and outbox differ: %v (%v)", job, err)
	}
	page = a.ok("GET "+runs+"?taskId="+id+"&triggerType=MANUAL&status=QUEUED", "", "").(map[string]any)
	if page["total"] != float64(1) || page["list"].([]any)[0].(map[string]any)["id"] != runID {
		a.t.Fatalf("unexpected run page: %v", page)
	}
	if find := a.ok("GET "+runs+"/:id", runID, "").(map[string]any); find["executionKey"] != jobKey {
		a.t.Fatalf("unexpected execution details: %v", find)
	}
	a.call("DELETE "+path+"/:id?expectedVersion=2", id, "", http.StatusConflict)
	a.ok("DELETE "+path+"/:id?expectedVersion=3", id, "")
	a.call("GET "+path+"/:id", id, "", http.StatusNotFound)
	replay := a.ok("POST "+path+"/:id/run", id, "").(map[string]any)
	if replay["id"] != runID || replay["taskId"] != nil || replay["status"] != "SKIPPED" {
		a.t.Fatalf("manual run was not retained after definition deletion: %v", replay)
	}
	a.call("DELETE "+runs+"/:id", runID, "", http.StatusConflict)

	for index, key := range []string{"scheduled-http-single", "scheduled-http-bulk"} {
		recordID := int64(991 + index)
		_, err := pool.Exec(ctx, `INSERT INTO scheduled_task_runs
		    (id, task_name, handler_key, trigger_type, status, execution_key, definition_version, finished_at)
		    VALUES ($1, 'HTTP fixture', 'system.health-check', 'SCHEDULED', 'SUCCESS', $2, 1, now())`, recordID, key)
		if err != nil {
			a.t.Fatal(err)
		}
	}
	a.ok("DELETE "+runs+"/:id", "991", "")
	a.call("GET "+runs+"/:id", "991", "", http.StatusNotFound)
	if deleted := a.ok("DELETE "+runs+"/clean", "", ""); deleted != float64(1) {
		a.t.Fatalf("unexpected history cleanup count: %v", deleted)
	}
	checkSchedulerHTTPOutbox(a.t, pool, taskID)
}

func checkSchedulerHTTPOutbox(t *testing.T, pool *pgxpool.Pool, taskID int64) {
	t.Helper()
	var definitions, enqueues, retained int
	if err := pool.QueryRow(t.Context(), `SELECT
	    (SELECT count(*) FROM scheduled_task_outbox WHERE task_id=$1 AND operation IN ('UPSERT','REMOVE')),
	    (SELECT count(*) FROM scheduled_task_outbox WHERE task_id=$1 AND operation='ENQUEUE'),
	    (SELECT count(*) FROM scheduled_task_execution_tombstones WHERE execution_key IN ('scheduled-http-single','scheduled-http-bulk'))`,
		taskID).Scan(&definitions, &enqueues, &retained); err != nil || definitions != 4 || enqueues != 1 || retained != 2 {
		t.Fatalf("unexpected outbox or tombstones: definitions=%d enqueues=%d retained=%d err=%v", definitions, enqueues, retained, err)
	}
}
