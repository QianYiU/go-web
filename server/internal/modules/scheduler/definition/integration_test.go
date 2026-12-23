package definition

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"go-web/server/internal/modules/scheduler/core"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/shared/security"
	"go-web/server/internal/testutil"
)

type testIDs struct {
	next atomic.Int64
	fail atomic.Int64
}

func (ids *testIDs) NextID() (int64, error) {
	n := ids.next.Add(1)
	if n == ids.fail.Load() {
		return 0, errors.New("ID unavailable")
	}
	return n, nil
}

func healthPatch() Patch {
	name, handler, cron, zone := " Scheduled check ", core.HealthCheck, "0 3 * * *", "UTC"
	return Patch{Name: &name, HandlerKey: &handler, CronExpression: &cron, Timezone: &zone}
}

func TestDefinitionVersionAndManualReplay(t *testing.T) {
	pool := testutil.NewPostgres(t)
	ctx := t.Context()
	st := store.New(pool)
	ids := &testIDs{}
	svc := New(st, ids)
	actor := security.Actor{ID: 42}
	on := int32(1)
	input := healthPatch()
	input.Status = &on

	ids.fail.Store(2)
	if _, err := svc.Create(ctx, actor, input); err == nil {
		t.Fatal("outbox failure committed definition")
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM scheduled_tasks").Scan(&count); err != nil || count != 0 {
		t.Fatalf("failed create left %d tasks: %v", count, err)
	}
	task, err := svc.Create(ctx, actor, input)
	if err != nil || task.Version != 1 || task.SyncStatus != "PENDING" || task.TimeoutMs != core.DefaultTimeoutMs {
		t.Fatalf("initial task: %v %v", task, err)
	}
	id, err := strconv.ParseInt(task.ID, 10, 64)
	if err != nil {
		t.Fatal(err)
	}

	var changes sync.WaitGroup
	succeeded := atomic.Int32{}
	for range 2 {
		changes.Go(func() {
			_, err := svc.SetStatus(ctx, actor, id, 0, 1)
			if err == nil {
				succeeded.Add(1)
			} else {
				wantStatus(t, err, http.StatusConflict)
			}
		})
	}
	changes.Wait()
	if succeeded.Load() != 1 {
		t.Fatalf("successful updates=%d", succeeded.Load())
	}
	task, err = svc.Find(ctx, id)
	if err != nil || task.Version != 2 || task.Status != 0 {
		t.Fatalf("updated task: %v %v", task, err)
	}

	locked, err := st.TryWithSessionLock(ctx, id, func(ctx context.Context) error {
		_, err := svc.SetStatus(ctx, actor, id, 1, 2)
		wantStatus(t, err, http.StatusConflict)
		return nil
	})
	if err != nil || !locked {
		t.Fatalf("task execution lock: %v %v", locked, err)
	}

	key := uuid.NewString()
	first := make(chan string, 8)
	for range 8 {
		changes.Go(func() {
			record, err := svc.Trigger(ctx, actor, id, key)
			if err != nil || record.Status != "QUEUED" || record.DefinitionVersion != 2 || record.TaskName != task.Name {
				t.Errorf("manual record: %v %v", record, err)
				return
			}
			first <- record.ID
		})
	}
	changes.Wait()
	close(first)
	var runID string
	for id := range first {
		if runID != "" && runID != id {
			t.Fatalf("duplicate execution %s and %s", runID, id)
		}
		runID = id
	}
	if runID == "" {
		t.Fatal("no manual run")
	}
	if err := svc.Delete(ctx, actor, id, 2); err != nil {
		t.Fatal(err)
	}
	retry, err := svc.Trigger(ctx, actor, id, key)
	if err != nil || retry.ID != runID || retry.TaskID != nil || retry.SkipReason.String != "TASK_DELETED" {
		t.Fatalf("replayed execution: %v %v", retry, err)
	}
	var events, enqueues int
	if err = pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE operation='ENQUEUE') FROM scheduled_task_outbox WHERE task_id=$1`, id).Scan(&events, &enqueues); err != nil || events != 4 || enqueues != 1 {
		t.Fatalf("events=%d enqueues=%d %v", events, enqueues, err)
	}
}

func TestLogCleanupRequiresCurrentPermissionsAndTransactionalAudit(t *testing.T) {
	pool := testutil.NewPostgres(t)
	ctx := t.Context()
	ids := &testIDs{}
	svc := New(store.New(pool), ids)
	const sid = "affb1cd7-1b6d-4f3a-a41d-bbf6058da9d7"
	actor := security.Actor{ID: 1, SessionID: sid}
	_, err := pool.Exec(ctx, `
	    INSERT INTO users(id,email,username,password_hash) VALUES (1,'actor@test','actor','hash');
	    INSERT INTO auth_sessions(id,user_id,expires_at,expiration_mode)
	        VALUES ('affb1cd7-1b6d-4f3a-a41d-bbf6058da9d7',1,now()+interval '1 day','fixed');
	    INSERT INTO roles(id,name,code,status) VALUES (1,'manager','manager',1);
	    INSERT INTO user_roles(user_id,role_id) VALUES (1,1);
	    INSERT INTO permissions (id,name,code,status) VALUES
	        (1,'create','scheduled-task:create',1),(2,'run','scheduled-task:run',1),
	        (3,'operation cleanup','operation-log:delete',1),(4,'login cleanup','login-log:delete',1);
	    INSERT INTO role_permissions(role_id,permission_id) VALUES (1,1),(1,2),(1,3);
	`)
	if err != nil {
		t.Fatal(err)
	}
	input := healthPatch()
	handler := core.CleanupLogs
	input.HandlerKey = &handler
	_, err = svc.Create(ctx, actor, input)
	wantStatus(t, err, http.StatusForbidden)
	if _, err = pool.Exec(ctx, "INSERT INTO role_permissions(role_id,permission_id) VALUES (1,4)"); err != nil {
		t.Fatal(err)
	}
	ids.fail.Store(1)
	if _, err = svc.Create(ctx, actor, input); err == nil {
		t.Fatal("failed security audit committed definition")
	}
	task, err := svc.Create(ctx, actor, input)
	if err != nil {
		t.Fatal(err)
	}
	id, err := strconv.ParseInt(task.ID, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	key := uuid.NewString()
	if _, err = svc.Trigger(ctx, actor, id, key); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, "UPDATE permissions SET status=0 WHERE id=4"); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Trigger(ctx, actor, id, key)
	wantStatus(t, err, http.StatusForbidden)
	var tasks, runs, audits int
	err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM scheduled_tasks),
	    (SELECT count(*) FROM scheduled_task_runs),
	    (SELECT count(*) FROM operation_logs WHERE category='security' AND module='scheduled-task')`).Scan(&tasks, &runs, &audits)
	if err != nil || tasks != 1 || runs != 1 || audits != 2 {
		t.Fatalf("cleanup authorization transaction: tasks=%d runs=%d audits=%d err=%v", tasks, runs, audits, err)
	}
}

func TestPreviewFixedClock(t *testing.T) {
	from := time.Date(2024, 3, 10, 5, 0, 0, 0, time.UTC)
	runs, err := Preview("30 2 * * *", "America/New_York", from)
	if err != nil || len(runs) != 5 || runs[0] != "2024-03-10T07:30:00.000Z" || runs[1] != "2024-03-11T06:30:00.000Z" {
		t.Fatalf("unexpected DST preview: %v %v", runs, err)
	}
}

func wantStatus(t *testing.T, err error, code int) {
	t.Helper()
	if mapped := httpx.FromError(err, false); mapped == nil || mapped.Code != code {
		t.Errorf("expected %d, got %v", code, err)
	}
}
