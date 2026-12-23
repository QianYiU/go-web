package handlers

import (
	"errors"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/modules/audit"
	"go-web/server/internal/modules/scheduler/core"
	"go-web/server/internal/modules/scheduler/run"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/testutil"
)

func TestPostgresRunRetentionCreatesTombstones(t *testing.T) {
	pool := testutil.NewPostgres(t)
	execSQL(t, pool, `
		INSERT INTO scheduled_task_runs (id, task_name, handler_key, trigger_type, status, execution_key, definition_version, finished_at)
		SELECT i, 'Scheduled fixture', 'system.health-check', 'SCHEDULED', 'SUCCESS', 'old-' || i, 1, now() - interval '31 days'
		FROM generate_series(1, 503) AS i;
		INSERT INTO scheduled_task_runs (id, task_name, handler_key, trigger_type, status, execution_key, definition_version, finished_at)
		VALUES
		(504, 'Recovery fixture', 'system.health-check', 'RECOVERY', 'FAILED', 'old-recovery', 1, now() - interval '31 days'),
		(505, 'Manual fixture', 'system.health-check', 'MANUAL', 'SUCCESS', 'old-manual', 1, now() - interval '31 days'),
		(506, 'Recent fixture', 'system.health-check', 'SCHEDULED', 'SUCCESS', 'recent', 1, now() - interval '29 days'),
		(507, 'Pending fixture', 'system.health-check', 'SCHEDULED', 'QUEUED', 'pending', 1, NULL)`)
	s := store.New(pool)
	service := New(s, nil, run.New(s), nil)
	claim := taskClaim(core.CleanupRuns, "{}", 5000)
	result := execute[runCleanupResult](t, service, t.Context(), claim)
	if result.DeletedCount != 504 || result.RetentionDays != 30 {
		t.Fatalf("cleanup = %+v", result)
	}
	assertCount(t, pool, 3, "SELECT count(*) FROM scheduled_task_runs WHERE id IN (505, 506, 507)")
	assertCount(t, pool, 504, "SELECT count(*) FROM scheduled_task_execution_tombstones WHERE run_id <= 504")
	assertCount(t, pool, 1, `SELECT count(*) FROM scheduled_task_execution_tombstones
		WHERE execution_key='old-recovery' AND run_id=504 AND terminal_status='FAILED'`)
	result = execute[runCleanupResult](t, service, t.Context(), claim)
	if result.DeletedCount != 0 {
		t.Fatalf("cleanup retry = %+v", result)
	}
}

type fixtureIDs int64

func (id *fixtureIDs) NextID() (int64, error) {
	*id++
	return int64(*id), nil
}

func TestPostgresLogRetentionRechecksManualActorAtExecution(t *testing.T) {
	pool := testutil.NewPostgres(t)
	execSQL(t, pool, `
		INSERT INTO users(id, username, email, password_hash) VALUES (1, 'initiator', 'initiator@example.test', 'hash');
		INSERT INTO roles(id, name, code) VALUES (1, 'Manager', 'manager');
		INSERT INTO user_roles(user_id, role_id) VALUES (1, 1);
		INSERT INTO permissions(id, name, code) VALUES
			(1, 'Delete operation logs', 'operation-log:delete'),
			(2, 'Delete login logs', 'login-log:delete'),
			(3, 'Run scheduled tasks', 'scheduled-task:run');
		INSERT INTO role_permissions(role_id, permission_id) VALUES (1,1),(1,2),(1,3);
		INSERT INTO operation_logs(id, category, module, action, method, url, status, created_at) VALUES
			(1,'operation','data','edit','PUT','/data',1, now() - interval '181 days'),
			(2,'operation','data','edit','PUT','/data',1, now() - interval '182 days'),
			(3,'security','data','edit','PUT','/data',1, now() - interval '365 days'),
			(4,'operation','data','edit','PUT','/data',1, now() - interval '179 days');
		INSERT INTO login_logs(id, username, status, created_at) VALUES
			(1,'member',1, now() - interval '181 days'), (2,'member',0, now() - interval '182 days'),
			(3,'member',1, now() - interval '179 days')`)
	s := store.New(pool)
	ids := fixtureIDs(1000)
	service := New(s, nil, nil, audit.New(s, nil, &ids))
	claim := taskClaim(core.CleanupLogs, "{}", 5000)
	claim.Run.TriggerType = string(core.Manual)
	claim.Run.TriggeredBy = pgtype.Int8{Int64: 1, Valid: true}
	preview := execute[audit.CleanupSummary](t, service, t.Context(), claim)
	if !preview.DryRun || preview.RetentionDays != 180 || preview.Cutoff == "" ||
		preview.Operation.CandidateCount == nil || *preview.Operation.CandidateCount != 2 ||
		preview.Login.CandidateCount == nil || *preview.Login.CandidateCount != 2 ||
		preview.Operation.DeletedCount != 0 || preview.Login.DeletedCount != 0 {
		t.Fatalf("preview = %+v", preview)
	}
	assertCount(t, pool, 4, "SELECT count(*) FROM operation_logs")
	assertCount(t, pool, 3, "SELECT count(*) FROM login_logs")

	claim.Run.Parameters = []byte(`{"dryRun":false,"batchSize":1,"maxBatches":1}`)
	for _, tc := range []struct{ disable, enable string }{
		{"UPDATE permissions SET status=0 WHERE id=1", "UPDATE permissions SET status=1 WHERE id=1"},
		{"UPDATE permissions SET status=0 WHERE id=2", "UPDATE permissions SET status=1 WHERE id=2"},
		{"UPDATE permissions SET status=0 WHERE id=3", "UPDATE permissions SET status=1 WHERE id=3"},
		{"UPDATE users SET status=0 WHERE id=1", "UPDATE users SET status=1 WHERE id=1"},
	} {
		execSQL(t, pool, tc.disable)
		assertForbidden(t, service, claim)
		assertCount(t, pool, 4, "SELECT count(*) FROM operation_logs")
		assertCount(t, pool, 3, "SELECT count(*) FROM login_logs")
		execSQL(t, pool, tc.enable)
	}
	missing := claim
	missing.Run.TriggeredBy = pgtype.Int8{}
	assertForbidden(t, service, missing)

	batch := execute[audit.CleanupSummary](t, service, t.Context(), claim)
	if batch.DryRun || batch.Operation.DeletedCount != 1 || batch.Login.DeletedCount != 1 ||
		batch.Operation.Batches != 1 || batch.Login.Batches != 1 || !batch.Operation.HasMore || !batch.Login.HasMore {
		t.Fatalf("bounded cleanup = %+v", batch)
	}
	assertCount(t, pool, 2, `SELECT count(*) FROM operation_logs WHERE id > 1000
		AND category='security' AND user_id=1 AND action='clean'
		AND params::jsonb @> '{"taskId":"21","runId":"17","triggeredBy":"1","deletedCount":1}'::jsonb`)

	scheduled := taskClaim(core.CleanupLogs, `{"dryRun":false}`, 5000)
	remainder := execute[audit.CleanupSummary](t, service, t.Context(), scheduled)
	if remainder.Operation.DeletedCount != 1 || remainder.Login.DeletedCount != 1 ||
		remainder.Operation.HasMore || remainder.Login.HasMore {
		t.Fatalf("scheduled cleanup = %+v", remainder)
	}
	assertCount(t, pool, 2, "SELECT count(*) FROM operation_logs WHERE id IN (3, 4)")
	assertCount(t, pool, 0, "SELECT count(*) FROM operation_logs WHERE id IN (1, 2)")
	assertCount(t, pool, 1, "SELECT count(*) FROM login_logs WHERE id=3")
	assertCount(t, pool, 0, "SELECT count(*) FROM login_logs WHERE id IN (1, 2)")
}

func assertForbidden(t *testing.T, service *Service, claim core.Claim) {
	t.Helper()
	raw, err := service.Execute(t.Context(), claim)
	var apiErr *httpx.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != http.StatusForbidden || raw != nil {
		t.Fatalf("manual audit execution = %s, %v", raw, err)
	}
}
