package app_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	redisclient "github.com/redis/go-redis/v9"

	"go-web/server/internal/app"
	"go-web/server/internal/db"
	"go-web/server/internal/modules/scheduler/core"
	"go-web/server/internal/modules/system/sysconfig"
	"go-web/server/internal/platform/config"
	"go-web/server/internal/seed"
	"go-web/server/internal/testutil"
)

// TestCommands exercises the binaries built by make test-integration. Child
// processes run outside the project directory with no developer .env file.
func TestCommands(t *testing.T) {
	bin := os.Getenv("GO_WEB_TEST_BIN")
	if bin == "" {
		t.Skip("run make test-integration to check the compiled commands")
	}
	pool := testutil.NewPostgres(t)
	ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
	defer cancel()
	dir := t.TempDir()
	dsn := testDSN(t, pool)
	prefix := "go-web:cmd:" + uuid.NewString()
	redis := os.Getenv("GO_WEB_TEST_REDIS_ADDR")
	asynqDB, err := strconv.Atoi(os.Getenv("GO_WEB_TEST_ASYNQ_REDIS_DB"))
	if err != nil || redis == "" {
		t.Fatal("set the test Redis address and queue DB")
	}
	cacheDB, err := strconv.Atoi(os.Getenv("GO_WEB_TEST_REDIS_DB"))
	if err != nil || cacheDB == asynqDB {
		t.Fatal("set a distinct test Redis cache DB")
	}
	t.Cleanup(func() {
		client := redisclient.NewClient(&redisclient.Options{Addr: redis, DB: cacheDB, Password: os.Getenv("GO_WEB_TEST_REDIS_PASSWORD")})
		defer client.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		it := client.Scan(ctx, 0, prefix+":*", 100).Iterator()
		var keys []string
		for it.Next(ctx) {
			keys = append(keys, it.Val())
		}
		if err := it.Err(); err != nil {
			t.Error(err)
		}
		if len(keys) > 0 {
			if err := client.Del(ctx, keys...).Err(); err != nil {
				t.Error(err)
			}
		}
	})
	cmd := func(name string, args ...string) *exec.Cmd {
		c := exec.CommandContext(ctx, filepath.Join(bin, name), args...)
		c.Dir = dir
		c.Env = []string{"DATABASE_URL=" + dsn, "APP_ENV=production", "REDIS_PREFIX=" + prefix,
			"REDIS_ADDR=" + redis, "REDIS_PASSWORD=" + os.Getenv("GO_WEB_TEST_REDIS_PASSWORD"),
			"REDIS_DB=" + os.Getenv("GO_WEB_TEST_REDIS_DB"), "ASYNQ_REDIS_DB=" + strconv.Itoa(asynqDB)}
		return c
	}
	secret := "Seed9-" + uuid.NewString()
	run := func(c *exec.Cmd, wantOK bool) []byte {
		t.Helper()
		out, err := c.CombinedOutput()
		if bytes.Contains(out, []byte(secret)) || bytes.Contains(out, []byte(dsn)) {
			t.Fatal("command exposed credentials")
		}
		if (err == nil) != wantOK {
			t.Fatalf("%s success=%t, expected %t (%v)", filepath.Base(c.Path), err == nil, wantOK, err)
		}
		return out
	}
	// A failed production bootstrap must leave the core empty and the node free.
	run(cmd("seed"), false)
	initialize := cmd("seed")
	initialize.Env = append(initialize.Env, "SEED_SUPER_ADMIN_EMAIL=Admin@Example.org", "SEED_SUPER_ADMIN_USERNAME=provisioned", "SEED_SUPER_ADMIN_PASSWORD="+secret, "PASSWORD_HASH_WRITE_MODE=scrypt-v1")
	if out := run(initialize, true); string(bytes.TrimSpace(out)) != `{"initialized":true}` {
		t.Fatal("expected only the initialization result on first run")
	}
	// Existing data does not require credentials again.
	if out := run(cmd("seed"), true); string(bytes.TrimSpace(out)) != `{"initialized":false}` {
		t.Fatal("unexpected output when synchronizing existing data")
	}
	for _, name := range []string{seed.AuthSessionCleanupCommand, seed.LogCleanupCommand} {
		var registered seed.Registration
		if err := json.Unmarshal(run(cmd("seed", name), true), &registered); err != nil || !registered.Created || registered.ID <= 0 {
			t.Fatal("invalid cleanup registration result", name)
		}
	}
	var id int64
	var hash string
	if err := pool.QueryRow(ctx, `SELECT id,password_hash FROM users WHERE username='provisioned' AND email='admin@example.org'
		AND (SELECT count(*) FROM users)=1 AND (SELECT count(*) FROM sys_configs)=6
		AND EXISTS (SELECT 1 FROM sys_configs WHERE key='sys.account.registerEnabled' AND value='false')
		AND (SELECT count(*) FROM scheduled_tasks WHERE status=0 AND parameters->>'dryRun'='true')=2`).Scan(&id, &hash); err != nil {
		t.Fatal("production seed mismatch", err)
	}
	if id <= 0 || (id>>12)&1023 != 35 || !bytes.HasPrefix([]byte(hash), []byte("$scrypt$v1$")) {
		t.Fatal("seed did not use its own Snowflake node or configured password mode")
	}
	checkAdmin(t, dsn, id, secret, hash)
	for _, key := range []string{core.CleanupLogs, core.CleanupSessions} {
		var d core.Definition
		err := pool.QueryRow(ctx, "SELECT name,handler_key,parameters,cron_expression,timezone,timeout_ms FROM scheduled_tasks WHERE handler_key=$1", key).Scan(&d.Name, &d.HandlerKey, &d.Parameters, &d.CronExpression, &d.Timezone, &d.TimeoutMs)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.Validate(time.Now()); err != nil {
			t.Fatal("incompatible cleanup definition", err)
		}
	}

	// SMTP is opt-in. When it is off there is no consumer to start.
	run(cmd("worker"), true)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	listener.Close()
	api := cmd("api")
	run(cmd("api"), false)
	api.Env = append(api.Env, "DATABASE_STATEMENT_TIMEOUT_MS=25000", "CORS_ORIGINS=", "HTTP_ADDR="+addr, "JWT_SECRET="+uuid.NewString(), "JWT_REFRESH_SECRET="+uuid.NewString())
	worker := cmd("worker")
	// No email is enqueued here. SMTP delivery is covered by the fake server
	// in internal/platform/mail. This check focuses on the actual worker registration.
	worker.Env = append(worker.Env, "SMTP_ENABLED=true", "SMTP_HOST=127.0.0.1", "SMTP_PORT=1", "SMTP_FROM_EMAIL=sender@example.org")
	for _, c := range []*exec.Cmd{api, worker} {
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if c.ProcessState == nil {
				_ = c.Process.Kill()
				_ = c.Wait()
			}
		}()
	}
	inspector := asynq.NewInspector(asynq.RedisClientOpt{Addr: redis, Password: os.Getenv("GO_WEB_TEST_REDIS_PASSWORD"), DB: asynqDB})
	defer inspector.Close()
	waitUntil(t, func() bool {
		servers, err := inspector.Servers()
		if err != nil {
			t.Fatal("inspect mail worker", err)
		}
		for _, s := range servers {
			if s.PID == worker.Process.Pid && s.Queues[prefix+":mail"] == 1 && s.Concurrency == 5 {
				return true
			}
		}
		return false
	})
	client := &http.Client{Timeout: time.Second}
	defer client.CloseIdleConnections()
	check := func(path string) bool {
		res, err := client.Get("http://" + addr + path)
		if err != nil {
			return false
		}
		res.Body.Close()
		return res.StatusCode == http.StatusOK
	}
	waitUntil(t, func() bool { return check("/api/health") && check("/api/ready") })
	preflight, err := http.NewRequestWithContext(ctx, http.MethodOptions, "http://"+addr+"/api/auth/login", nil)
	if err != nil {
		t.Fatal(err)
	}
	preflight.Header.Set("Origin", "https://ui.example")
	preflight.Header.Set("Access-Control-Request-Method", "POST")
	res, err := client.Do(preflight)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden || res.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("explicitly empty CORS allowlist granted cross-origin access")
	}
	exerciseHTTP(t, "http://"+addr, secret, pool)
	var nodes []db.SnowflakeNode
	if err := json.Unmarshal(run(cmd("snowflake", "status"), true), &nodes); err != nil {
		t.Fatal("invalid node listing")
	}
	owners := map[int32]int32{}
	for _, n := range nodes {
		if n.OwnerToken.Valid {
			owners[n.WorkerID] = n.OwnerPid
		}
	}
	if len(owners) != 2 || owners[1] != int32(api.Process.Pid) || owners[2] != int32(worker.Process.Pid) {
		t.Fatal("unexpected live node assignments", owners)
	}
	if err := worker.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := worker.Wait(); err != nil {
		t.Fatal("worker shutdown", err)
	}
	drainRegistration(t, ctx, pool, api, "http://"+addr)
	var busy int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM snowflake_nodes WHERE owner_token IS NOT NULL OR released_at IS NULL").Scan(&busy); err != nil || busy != 0 {
		t.Fatal("node still claimed after shutdown", busy, err)
	}
}

// Keep a real request inside the first registration policy query beyond the
// former ten-second shutdown deadline. Both the insert and the transactional
// audit still need fresh IDs once the lock is released.
func drainRegistration(t *testing.T, ctx context.Context, pool *pgxpool.Pool, api *exec.Cmd, base string) {
	t.Helper()
	if _, err := pool.Exec(ctx, "UPDATE sys_configs SET value='true' WHERE key=$1", sysconfig.RegisterEnabledKey); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "LOCK TABLE sys_configs IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	body := jsonBody(map[string]string{"username": "draining", "email": "drain@example.org", "password": "Drain9-Test"})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/auth/register", bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	result := make(chan int, 1)
	go func() {
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			result <- 0
			return
		}
		resp.Body.Close()
		result <- resp.StatusCode
	}()
	waitUntil(t, func() bool {
		var blocked bool
		err := pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM pg_locks WHERE relation='sys_configs'::regclass AND NOT granted)").Scan(&blocked)
		return err == nil && blocked
	})
	if err := api.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case code := <-result:
		t.Fatalf("request ended before unlock with status %d", code)
	case <-time.After(11 * time.Second):
	}
	if conn, err := net.DialTimeout("tcp", req.URL.Host, time.Second); err == nil {
		conn.Close()
		t.Fatal("API still accepts new connections while draining")
	}
	var owned bool
	err = pool.QueryRow(ctx, "SELECT owner_token IS NOT NULL AND released_at IS NULL AND owner_pid=$1 FROM snowflake_nodes WHERE worker_id=1", api.Process.Pid).Scan(&owned)
	if err != nil || !owned {
		t.Fatalf("lost node while request was blocked: %v", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if code := <-result; code != http.StatusCreated {
		t.Fatalf("in-flight registration returned %d", code)
	}
	if err := api.Wait(); err != nil {
		t.Fatal("API shutdown", err)
	}
	var audited bool
	err = pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM users u JOIN operation_logs l ON l.url='/users/'||u.id::text
		WHERE u.username='draining' AND l.action='register' AND l.category='security' AND l.status=1)`).Scan(&audited)
	if err != nil || !audited {
		t.Fatalf("missing registration audit after shutdown: %v", err)
	}
}

func waitUntil(t *testing.T, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !fn() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for process readiness")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// A test session isolates the B6 policy check from A1's future HTTP login.
func checkAdmin(t *testing.T, dsn string, id int64, secret, hash string) {
	t.Helper()
	ctx := t.Context()
	cfg, err := config.Parse(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	cfg.Database.URL = dsn
	a, err := app.Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Error(err)
		}
	}()
	credential, err := a.Accounts.Lookup(ctx, " Admin@Example.ORG ", "")
	if err != nil || credential.ID != id || credential.PasswordHash != hash {
		t.Fatal("cannot look up initialized admin by normalized email", err)
	}
	if ok, err := a.Passwords.Verify(ctx, secret, credential.PasswordHash); err != nil || !ok {
		t.Fatal("cannot verify initialized admin credential")
	}
	sid := uuid.NewString()
	if err := a.Store.WithTxScope(ctx, pgx.TxOptions{}, func(_ *db.Queries, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO auth_sessions(id,user_id,expires_at,expiration_mode) VALUES($1,$2,now()+interval '1 hour','fixed')`, sid, id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	actor, err := a.Policy.Current(ctx, id, sid)
	if err != nil || !actor.IsSuperAdmin || actor.Username != "provisioned" {
		t.Fatal("cannot resolve seeded administrator", err)
	}
	view, err := a.Accounts.WithAccess(ctx, actor.ID)
	if err != nil || view.Username != actor.Username || len(view.Roles) != 1 || len(view.Permissions) != 54 || len(view.Menu) != 2 {
		t.Fatal("unexpected administrator profile or grants", err)
	}
	grants, err := a.Roles.GetAccess(ctx, actor, view.Roles[0].ID)
	if err != nil || len(grants.PermissionIDs) != len(view.Permissions) || len(grants.MenuIDs) != 24 {
		t.Fatal("role grants differ from bootstrap", err)
	}
	registration, err := a.Configs.FindByKey(ctx, sysconfig.RegisterEnabledKey)
	if err != nil || registration.Type != "boolean" || registration.Value != "false" {
		t.Fatal("production registration should start disabled", err)
	}
	file, err := os.Open("../../test/contract/routes.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	rows, err := csv.NewReader(file).ReadAll()
	if err != nil || len(rows) != 102 {
		t.Fatal("invalid route contract", err)
	}
	for _, row := range rows[1:] {
		if p := row[3]; p != "public" && p != "bearer" && !slices.Contains(actor.Permissions, p) {
			t.Errorf("seeded administrator missing permission %q", p)
		}
	}

}
