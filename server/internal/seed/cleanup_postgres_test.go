package seed

import (
	"context"
	"testing"

	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/password"
	"go-web/server/internal/testutil"
)

func TestRegisterCleanupTasksPostgres(t *testing.T) {
	pool := testutil.NewPostgres(t)
	seeder := New(store.New(pool), new(testIDs), password.WriteModeLegacy)
	for _, task := range []struct {
		register              func(context.Context) (Registration, error)
		handler, cron, params string
		timeout               int
	}{
		{seeder.RegisterAuthSessionCleanup, "auth.cleanup-sessions", "0 3 * * *",
			`{"retentionDays":30,"dryRun":true,"tokenBatchSize":100,"sessionBatchSize":25,"maxBatches":100}`, 300_000},
		{seeder.RegisterLogCleanup, "audit.cleanup-logs", "30 3 * * *",
			`{"retentionDays":180,"dryRun":true,"batchSize":500,"maxBatches":100}`, 30_000},
	} {
		t.Run(task.handler, func(t *testing.T) {
			type completion struct {
				result Registration
				err    error
			}
			start := make(chan struct{})
			done := make(chan completion, 2)
			for range 2 {
				go func() {
					<-start
					result, err := task.register(t.Context())
					done <- completion{result, err}
				}()
			}
			close(start)
			first, second := <-done, <-done
			if first.err != nil || second.err != nil || first.result.ID == 0 || first.result.ID != second.result.ID || first.result.Created == second.result.Created {
				t.Fatalf("concurrent registrations must share one task: %+v, %+v", first, second)
			}
			id := first.result.ID
			assertCount(t, pool, `SELECT count(*) FROM scheduled_tasks WHERE id=$1 AND handler_key=$2
				AND cron_expression=$3 AND parameters=$4::jsonb AND timeout_ms=$5 AND timezone='Asia/Shanghai'
				AND status=0 AND sync_status='SYNCED'`, 1, id, task.handler, task.cron, task.params, task.timeout)
			if _, err := pool.Exec(t.Context(), `UPDATE scheduled_tasks SET status=1, name='operator task', parameters='{"dryRun":false}' WHERE id=$1`, id); err != nil {
				t.Fatal(err)
			}
			rerun, err := task.register(t.Context())
			if err != nil || rerun != (Registration{ID: id}) {
				t.Fatalf("repeat registration = %+v, %v", rerun, err)
			}
			assertCount(t, pool, `SELECT count(*) FROM scheduled_tasks WHERE id=$1 AND status=1 AND name='operator task' AND parameters='{"dryRun":false}'`, 1, id)
		})
	}
	assertCounts(t, pool, map[string]int{"scheduled_tasks": 2, "scheduled_task_outbox": 0, "users": 0})
}
