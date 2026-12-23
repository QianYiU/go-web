package handlers

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"go-web/server/internal/modules/scheduler/core"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/testutil"
)

const (
	expiredSession = "00000000-0000-4000-8000-000000000001"
	revokedSession = "00000000-0000-4000-8000-000000000002"
)

func sessionFixture(t *testing.T, tokens int) (*pgxpool.Pool, *Service) {
	t.Helper()
	pool := testutil.NewPostgres(t)
	execSQL(t, pool, `
		INSERT INTO users(id, username, email, password_hash) VALUES (1, 'member', 'member@example.test', 'hash');
		INSERT INTO auth_sessions(id, user_id, expiration_mode, expires_at)
		VALUES ('00000000-0000-4000-8000-000000000001', 1, 'fixed', now() - interval '45 days')`)
	execSQL(t, pool, `
		INSERT INTO refresh_tokens(id, user_id, session_id, token_hash, expiration_mode, expires_at, used_at)
		SELECT i, 1, $1, 'expired-' || i, 'fixed', now() - interval '40 days', now() - interval '41 days'
		FROM generate_series(1, $2::int) AS i`, expiredSession, tokens)
	return pool, New(store.New(pool), nil, nil, nil)
}

func TestPostgresSessionRetentionPreviewAndBatchBounds(t *testing.T) {
	pool, service := sessionFixture(t, 10_000)
	execSQL(t, pool, `
		INSERT INTO auth_sessions(id, user_id, expiration_mode, expires_at, revoked_at) VALUES
		('00000000-0000-4000-8000-000000000002', 1, 'fixed', now() + interval '1 day', now() - interval '45 days'),
		('00000000-0000-4000-8000-000000000003', 1, 'fixed', now() - interval '45 days', now() - interval '1 day'),
		('00000000-0000-4000-8000-000000000004', 1, 'fixed', now() - interval '1 day', NULL),
		('00000000-0000-4000-8000-000000000005', 1, 'fixed', now() + interval '1 day', NULL),
		('00000000-0000-4000-8000-000000000006', 1, 'sliding', now() + interval '1 day', NULL);
		INSERT INTO refresh_tokens(id, user_id, session_id, token_hash, expiration_mode, expires_at, used_at) VALUES
		(10001, 1, '00000000-0000-4000-8000-000000000005', 'fixed-history', 'fixed',
			now() - interval '90 days', now() - interval '91 days'),
		(10002, 1, '00000000-0000-4000-8000-000000000006', 'sliding-history', 'sliding',
			now() - interval '90 days', now() - interval '91 days')`)

	preview := execute[sessionPreview](t, service, t.Context(), taskClaim(core.CleanupSessions, "{}", 5000))
	if !preview.DryRun || preview.RetentionDays != 30 || preview.CandidateSessions != 2 ||
		preview.CandidateTokens != 10_000 || preview.EstimatedBatches != 100 {
		t.Fatalf("preview = %+v", preview)
	}
	assertCount(t, pool, 10_002, "SELECT count(*) FROM refresh_tokens")
	assertCount(t, pool, 6, "SELECT count(*) FROM auth_sessions")

	batch := execute[sessionCleanupResult](t, service, t.Context(), taskClaim(core.CleanupSessions, `{"dryRun":false,"maxBatches":1}`, 5000))
	if batch.DryRun || batch.DeletedTokens != 100 || batch.DeletedSessions != 1 || batch.Batches != 1 || batch.StopReason != "max-batches" {
		t.Fatalf("bounded first batch = %+v", batch)
	}
	assertCount(t, pool, 9900, "SELECT count(*) FROM refresh_tokens WHERE session_id=$1", expiredSession)
	assertCount(t, pool, 1, "SELECT count(*) FROM auth_sessions WHERE id=$1", expiredSession)
	assertCount(t, pool, 0, "SELECT count(*) FROM auth_sessions WHERE id=$1", revokedSession)

	rest := execute[sessionCleanupResult](t, service, t.Context(), taskClaim(core.CleanupSessions, `{"dryRun":false,"tokenBatchSize":500}`, 10000))
	if rest.DeletedTokens != 9900 || rest.DeletedSessions != 1 || rest.Batches != 21 || rest.StopReason != "idle" {
		t.Fatalf("remaining batches = %+v", rest)
	}
	assertCount(t, pool, 4, "SELECT count(*) FROM auth_sessions")
	assertCount(t, pool, 2, "SELECT count(*) FROM refresh_tokens WHERE id IN (10001, 10002) AND used_at IS NOT NULL")
}

func TestPostgresSessionRetentionSkipsLockedTokens(t *testing.T) {
	pool, service := sessionFixture(t, 2)
	lock, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback(context.Background())
	if _, err := lock.Exec(t.Context(), "SELECT id FROM refresh_tokens WHERE id = 1 FOR UPDATE"); err != nil {
		t.Fatal(err)
	}

	claim := taskClaim(core.CleanupSessions, `{"dryRun":false}`, 5000)
	batch := execute[sessionCleanupResult](t, service, t.Context(), claim)
	if batch.DeletedTokens != 1 || batch.DeletedSessions != 0 || batch.Batches != 2 || batch.StopReason != "idle" {
		t.Fatalf("locked batch = %+v", batch)
	}
	assertCount(t, pool, 1, "SELECT count(*) FROM refresh_tokens WHERE id = 1")
	assertCount(t, pool, 1, "SELECT count(*) FROM auth_sessions WHERE id=$1", expiredSession)
	if err := lock.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}

	batch = execute[sessionCleanupResult](t, service, t.Context(), claim)
	if batch.DeletedTokens != 1 || batch.DeletedSessions != 1 || batch.StopReason != "idle" {
		t.Fatalf("batch after unlock = %+v", batch)
	}
}

func TestPostgresSessionRetentionCancellationRollsBackInFlightDelete(t *testing.T) {
	pool, service := sessionFixture(t, 2)
	execSQL(t, pool, `
		CREATE FUNCTION slow_session_cleanup() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF OLD.id = 2 THEN PERFORM pg_sleep(3); END IF;
			RETURN OLD;
		END $$;
		CREATE TRIGGER delay_session_cleanup BEFORE DELETE ON refresh_tokens
		FOR EACH ROW EXECUTE FUNCTION slow_session_cleanup()`)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := service.Execute(ctx, taskClaim(core.CleanupSessions, `{"dryRun":false}`, 5000))
		result <- err
	}()
	waitForQuery(t, pool, "SchedulerSessionRetentionDeleteTokens")
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("execute canceled: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("session cleanup did not finish cancellation")
	}
	assertCount(t, pool, 2, "SELECT count(*) FROM refresh_tokens")
	assertCount(t, pool, 1, "SELECT count(*) FROM auth_sessions")
	assertCount(t, pool, 0, `SELECT count(*) FROM pg_stat_activity a
		WHERE datname=current_database() AND pid<>pg_backend_pid() AND xact_start IS NOT NULL
			AND query LIKE '%SchedulerSessionRetentionDeleteTokens%'
			AND EXISTS (SELECT 1 FROM pg_locks l WHERE l.pid=a.pid AND l.relation='refresh_tokens'::regclass)`)
}

func TestPostgresSessionRetentionStatementTimeoutKeepsCommittedTokens(t *testing.T) {
	pool, service := sessionFixture(t, 2)
	execSQL(t, pool, `
		CREATE FUNCTION slow_session_parent_cleanup() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN PERFORM pg_sleep(3); RETURN OLD; END $$;
		CREATE TRIGGER delay_session_parent_cleanup BEFORE DELETE ON auth_sessions
		FOR EACH ROW EXECUTE FUNCTION slow_session_parent_cleanup()`)

	claim := taskClaim(core.CleanupSessions, `{"dryRun":false}`, 5000)
	batch := execute[sessionCleanupResult](t, service, t.Context(), claim)
	if batch.DeletedTokens != 2 || batch.DeletedSessions != 0 || batch.Batches != 1 || batch.StopReason != "budget" {
		t.Fatalf("partially committed batch = %+v", batch)
	}
	assertCount(t, pool, 0, "SELECT count(*) FROM refresh_tokens")
	assertCount(t, pool, 1, "SELECT count(*) FROM auth_sessions")
	execSQL(t, pool, "DROP TRIGGER delay_session_parent_cleanup ON auth_sessions")
	batch = execute[sessionCleanupResult](t, service, t.Context(), claim)
	if batch.DeletedTokens != 0 || batch.DeletedSessions != 1 || batch.StopReason != "idle" {
		t.Fatalf("resumed batch = %+v", batch)
	}
}

func waitForQuery(t *testing.T, pool *pgxpool.Pool, marker string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		var active bool
		err := pool.QueryRow(ctx, `SELECT EXISTS (
			SELECT 1 FROM pg_stat_activity a WHERE datname=current_database() AND wait_event='PgSleep'
			AND query LIKE '%' || $1 || '%'
			AND EXISTS (SELECT 1 FROM pg_locks l WHERE l.pid=a.pid AND l.relation='refresh_tokens'::regclass))`, marker).Scan(&active)
		if err != nil {
			t.Fatal(err)
		}
		if active {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("query %s did not start: %v", marker, ctx.Err())
		case <-ticker.C:
		}
	}
}
