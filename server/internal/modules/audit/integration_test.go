package audit

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/security"
	"go-web/server/internal/testutil"
)

type testIDs struct{ next atomic.Int64 }

func (ids *testIDs) NextID() (int64, error) { return ids.next.Add(1), nil }

type failingIDs struct{ err error }

func (ids failingIDs) NextID() (int64, error) { return 0, ids.err }

func logFixture(t *testing.T) (*pgxpool.Pool, *Service, security.Actor) {
	t.Helper()
	pool := testutil.NewPostgres(t)
	_, err := pool.Exec(t.Context(), `
		INSERT INTO users(id,email,username,password_hash) VALUES (1,'manager@example.test','manager','hash');
		INSERT INTO auth_sessions(id,user_id,expires_at,expiration_mode)
			VALUES ('00000000-0000-4000-8000-000000000001',1,now()+interval '1 day','fixed');
		INSERT INTO roles(id,name,code,status) VALUES (1,'Manager','manager',1);
		INSERT INTO user_roles(user_id,role_id) VALUES (1,1);
		INSERT INTO permissions(id,name,code,status) VALUES
			(1,'Delete operation logs','operation-log:delete',1),(2,'Delete login logs','login-log:delete',1),
			(3,'Run scheduled task','scheduled-task:run',1);
		INSERT INTO role_permissions(role_id,permission_id) VALUES (1,1),(1,2),(1,3);
		INSERT INTO login_logs(id,username,status,created_at) VALUES
			(1,'alpha',1,'2026-01-01 00:00:00'),(2,'alpha',0,'2026-01-02 00:00:00'),
			(3,'alpha',1,'2026-01-03 00:00:00'),(4,'beta',1,'2026-01-03 00:00:00');
		INSERT INTO operation_logs(id,category,module,action,method,url,status,created_at) VALUES
			(1,'operation','data','edit','PUT','/data',1,'2026-01-01 00:00:00'),
			(2,'security','data','edit','PUT','/data',1,'2026-01-01 00:00:00'),
			(3,'operation','data','create','POST','/data',1,'2026-01-02 00:00:00'),
			(4,'operation','other','create','POST','/other',1,'2026-01-03 00:00:00');
	`)
	if err != nil {
		t.Fatal(err)
	}
	s := store.New(pool)
	ids := new(testIDs)
	ids.next.Store(1000)
	policy := security.New(s, auditwrite.New(s, ids))
	actor, err := policy.Current(t.Context(), 1, "00000000-0000-4000-8000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	svc := New(s, policy, ids)
	svc.now = func() time.Time { return time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC).Add(MinRetentionDays * day) }
	return pool, svc, actor
}

func TestPostgresAuditListsAndDeletes(t *testing.T) {
	pool, svc, actor := logFixture(t)
	ctx := t.Context()
	login, err := svc.ListLogin(ctx, actor, PageQuery{Page: 1, PageSize: 2, Keyword: "alpha"})
	if err != nil || login.Total != 3 || login.TotalPages != 2 || len(login.List) != 2 || login.List[0].ID != "3" ||
		len(login.List[0].AllowedActions) != 0 || login.List[1].ID != "2" || len(login.List[1].AllowedActions) != 1 {
		t.Fatalf("login page = %+v, %v", login, err)
	}
	operation, err := svc.ListOperation(ctx, actor, PageQuery{Page: 1, PageSize: 10, Keyword: "data"})
	if err != nil || operation.Total != 3 || len(operation.List) != 3 || operation.List[0].ID != "3" || operation.List[1].ID != "2" ||
		len(operation.List[0].AllowedActions) != 1 || len(operation.List[1].AllowedActions) != 0 || len(operation.List[2].AllowedActions) != 1 {
		t.Fatalf("operation page = %+v, %v", operation, err)
	}
	withoutDelete := actor
	withoutDelete.Permissions = nil
	operation, err = svc.ListOperation(ctx, withoutDelete, PageQuery{Page: 1, PageSize: 10, Keyword: "data"})
	if err != nil || len(operation.List) == 0 || len(operation.List[0].AllowedActions) != 0 {
		t.Fatalf("view-only page = %+v, %v", operation, err)
	}
	checkStatus(t, svc.Delete(ctx, actor, OperationLog, 2), http.StatusForbidden)
	checkStatus(t, svc.Delete(ctx, actor, LoginLog, 3), http.StatusForbidden)
	checkStatus(t, svc.Delete(ctx, actor, OperationLog, 99), http.StatusNotFound)
	if err := svc.Delete(ctx, actor, OperationLog, 1); err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, actor, LoginLog, 1); err != nil {
		t.Fatal(err)
	}
	checkStatus(t, svc.Delete(ctx, actor, OperationLog, 1), http.StatusNotFound)
	var count int
	err = pool.QueryRow(ctx, `SELECT count(*) FROM operation_logs WHERE category='security' AND action='delete'
		AND module IN ('login-log','operation-log') AND params::jsonb @> '{"targetId":"1","deletedCount":1}'::jsonb`).Scan(&count)
	if err != nil || count != 2 {
		t.Fatalf("delete audit count = %d, %v", count, err)
	}
}

func TestPostgresAuditCleanupAndRollback(t *testing.T) {
	pool, svc, actor := logFixture(t)
	ctx := t.Context()
	lock, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback(context.Background())
	if _, err := lock.Exec(ctx, `SELECT id FROM login_logs WHERE id = 1 FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	result, err := svc.Clean(ctx, actor, LoginLog)
	if err != nil || result.DeletedCount != 1 || !result.HasMore || result.Cutoff != "2026-01-03T00:00:00.000Z" {
		t.Fatalf("cleanup while oldest row locked = %+v, %v", result, err)
	}
	if err := lock.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	result, err = svc.Clean(ctx, actor, LoginLog)
	if err != nil || result.DeletedCount != 1 || result.HasMore {
		t.Fatalf("cleanup after unlock = %+v, %v", result, err)
	}
	result, err = svc.Clean(ctx, actor, LoginLog)
	if err != nil || result.DeletedCount != 0 || result.HasMore {
		t.Fatalf("empty cleanup = %+v, %v", result, err)
	}
	broken := errors.New("audit IDs unavailable")
	failing := New(svc.store, security.New(svc.store, auditwrite.New(svc.store, failingIDs{broken})), failingIDs{broken})
	failing.now = svc.now
	if _, err := failing.Clean(ctx, actor, OperationLog); !errors.Is(err, broken) {
		t.Fatalf("cleanup with failed audit = %v", err)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM operation_logs WHERE id IN (1,2,3,4)`).Scan(&count); err != nil || count != 4 {
		t.Fatalf("retained rows after rollback = %d, %v", count, err)
	}
	preview, err := svc.CleanScheduled(ctx, CleanupOptions{}, ScheduledCleanup{TaskID: 10, RunID: 11})
	if err != nil || !preview.DryRun || preview.Operation.CandidateCount == nil || *preview.Operation.CandidateCount != 2 || preview.Operation.DeletedCount != 0 {
		t.Fatalf("preview = %+v, %v", preview, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE permissions SET status=0 WHERE code='login-log:delete'`); err != nil {
		t.Fatal(err)
	}
	_, err = svc.CleanScheduled(ctx, CleanupOptions{Execute: true}, ScheduledCleanup{TaskID: 10, RunID: 11, Manual: true, InitiatorID: 1})
	checkStatus(t, err, http.StatusForbidden)
	batch, err := svc.CleanScheduled(ctx, CleanupOptions{Execute: true, BatchSize: 1, MaxBatches: 1}, ScheduledCleanup{TaskID: 10, RunID: 11})
	if err != nil || batch.DryRun || batch.Operation.DeletedCount != 1 || !batch.Operation.HasMore || batch.Operation.Batches != 1 {
		t.Fatalf("scheduled batch = %+v, %v", batch, err)
	}
	err = pool.QueryRow(ctx, `SELECT count(*) FROM operation_logs WHERE category='security'
		AND (id=2 OR (module='operation-log' AND action='clean' AND params::jsonb @> '{"taskId":"10","runId":"11"}'::jsonb))`).Scan(&count)
	if err != nil || count != 2 {
		t.Fatalf("protected and scheduled audit rows = %d, %v", count, err)
	}
}
