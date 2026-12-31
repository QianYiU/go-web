// Package e2e exercises separately built processes over real HTTP, PostgreSQL
// and Redis. No developer dotenv file is inherited by the child processes.
package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"

	"go-web/server/internal/modules/scheduler/core"
	"go-web/server/internal/testutil"
)

func TestSchedulerProcesses(t *testing.T) {
	bin := os.Getenv("GO_WEB_TEST_BIN")
	if bin == "" {
		t.Skip("run make test-e2e to exercise real processes")
	}
	// Use a previous build for a real upgrade/rollback drill when supplied.
	// The normal suite exercises the same transitions as same-version restarts.
	previous := os.Getenv("GO_WEB_TEST_PREVIOUS_BIN")
	if previous == "" {
		previous = bin
	}
	pool := testutil.NewPostgres(t)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	dir := t.TempDir()
	prefix, redis := testutil.ProcessRedis(t, core.QueueName)
	cmd := func(build, name string) *exec.Cmd {
		c := exec.CommandContext(ctx, filepath.Join(build, name))
		c.Dir = dir
		c.Env = []string{
			"DATABASE_URL=" + testutil.PostgresDSN(t, pool), "APP_ENV=production",
			"REDIS_ADDR=" + redis.Addr, "REDIS_PASSWORD=" + redis.Password, "REDIS_PREFIX=" + prefix,
			"REDIS_DB=" + os.Getenv("GO_WEB_TEST_REDIS_DB"), "ASYNQ_REDIS_DB=" + strconv.Itoa(redis.DB),
		}
		return c
	}
	secret := "Retention9-" + uuid.NewString()
	seed := cmd(bin, "seed")
	seed.Env = append(seed.Env, "SEED_SUPER_ADMIN_PASSWORD="+secret, "SEED_SUPER_ADMIN_EMAIL=admin@example.org")
	if err := seed.Run(); err != nil {
		t.Fatal("seed", err)
	}
	client := http.Client{Timeout: 4 * time.Second}
	defer client.CloseIdleConnections()
	const origin = "https://console.example.org"
	host := "127.0.0.1:" + freePort(t)
	base := "http://" + host + "/api"
	apiEnv := []string{"HTTP_ADDR=" + host, "CORS_ORIGINS=" + origin, "JWT_SECRET=" + uuid.NewString(), "JWT_REFRESH_SECRET=" + uuid.NewString(), "SWAGGER_ENABLED=false"}
	startAPI := func(build string) func() {
		api := cmd(build, "api")
		api.Env = append(api.Env, apiEnv...)
		return startProcess(t, &client, api, base+"/health/readiness")
	}
	stopAPI := startAPI(previous)
	defer stopAPI()
	preflight, _ := http.NewRequestWithContext(ctx, "OPTIONS", base+"/scheduled-task/1/run", nil)
	preflight.Header.Set("Origin", origin)
	preflight.Header.Set("Access-Control-Request-Method", "POST")
	preflight.Header.Set("Access-Control-Request-Headers", "authorization,idempotency-key")
	res, err := client.Do(preflight)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 204 || res.Header.Get("Access-Control-Allow-Origin") != origin || res.Header.Get("Access-Control-Allow-Credentials") != "true" || !strings.Contains(res.Header.Get("Access-Control-Allow-Headers"), "Idempotency-Key") {
		t.Fatal("credentialed preflight failed")
	}
	var token string
	request := func(method, path, body, key string, status int) map[string]any {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, base+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var result struct {
			Data    map[string]any
			Success bool
			TraceID string
		}
		if json.NewDecoder(res.Body).Decode(&result) != nil || res.StatusCode != status || !result.Success || result.TraceID == "" || res.Header.Get("X-Trace-Id") != result.TraceID || res.Header.Get("Access-Control-Allow-Origin") != origin {
			t.Fatalf("%s %s: HTTP %d, want %d", method, path, res.StatusCode, status)
		}
		return result.Data
	}
	token = request("POST", "/auth/login", fmt.Sprintf(`{"username":"super_admin","password":%q}`, secret), "", 200)["accessToken"].(string)
	if _, err := pool.Exec(ctx, `INSERT INTO auth_sessions(id,user_id,expires_at,expiration_mode)
 SELECT '00000000-0000-4000-8000-000000000505',id,now()-interval '45 days','fixed' FROM users WHERE username='super_admin';
 INSERT INTO refresh_tokens(id,user_id,session_id,token_hash,expiration_mode,expires_at,used_at)
 SELECT 100+i,user_id,id,md5(i::text),'fixed',now()-interval '40 days',now()-interval '41 days' FROM auth_sessions,generate_series(1,3) i WHERE id='00000000-0000-4000-8000-000000000505'`); err != nil {
		t.Fatal(err)
	}
	checkTokens := func(want int) {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM refresh_tokens WHERE session_id='00000000-0000-4000-8000-000000000505'`).Scan(&n); err != nil || n != want {
			t.Fatalf("tokens=%d want %d: %v", n, want, err)
		}
	}
	tasks := map[string]string{}
	runs := map[string]string{}
	type identity struct{ executionKey, jobID string }
	identities := make(map[string]identity)
	trigger := func(id string) string {
		t.Helper()
		key := uuid.NewString()
		post := func() string { return request("POST", "/scheduled-task/"+id+"/run", "", key, 202)["id"].(string) }
		first := post()
		if post() != first {
			t.Fatal("duplicate manual run")
		}
		run := request("GET", "/scheduled-task-run/"+first, "", "", 200)
		identities[first] = identity{run["executionKey"].(string), run["bullJobId"].(string)}
		return first
	}
	for _, handler := range core.Handlers() {
		data := request("POST", "/scheduled-task", fmt.Sprintf(`{"name":%q,"handlerKey":%q,"status":0,"cronExpression":"*/3 * * * * *","timezone":"Asia/Singapore"}`, handler.Key, handler.Key), "", 201)
		id := data["id"].(string)
		tasks[handler.Key] = id
		runs[handler.Key] = trigger(id)
	}
	// The previous API has committed all four jobs before either worker exists.
	stopAPI()
	stopAPI = startAPI(bin)
	defer stopAPI()
	startWorker := func(build, node string) func() {
		worker := cmd(build, "worker")
		p := freePort(t)
		worker.Env = append(worker.Env, "WORKER_HEALTH_PORT="+p, "SNOWFLAKE_WORKER_ID="+node, "SMTP_ENABLED=false")
		return startProcess(t, &client, worker, "http://127.0.0.1:"+p+"/ready")
	}
	first := startWorker(bin, "2")
	defer first()
	second := startWorker(bin, "4")
	defer second()
	await := func(id string) map[string]any {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(400 * time.Millisecond) {
			run := request("GET", "/scheduled-task-run/"+id, "", "", 200)
			if want, ok := identities[id]; ok && (run["id"] != id || run["executionKey"] != want.executionKey || run["bullJobId"] != want.jobID) {
				t.Fatalf("execution identity changed for run %s", id)
			}
			switch run["status"] {
			case "QUEUED", "RUNNING":
				continue
			case "SUCCESS":
				if run["attemptCount"] != float64(1) || run["errorMessage"] != nil || run["finishedAt"] == nil {
					t.Fatalf("invalid execution %v", run)
				}
				return run["output"].(map[string]any)
			default:
				t.Fatalf("unexpected execution %v", run)
			}
		}
		t.Fatalf("run %s did not finish", id)
		return nil
	}
	for handler, id := range runs {
		output := await(id)
		switch handler {
		case core.CleanupSessions:
			if output["dryRun"] != true || output["candidateSessions"] != float64(1) || output["candidateTokens"] != float64(3) {
				t.Fatalf("unexpected preview %v", output)
			}
			checkTokens(3)
		case core.CleanupLogs:
			if output["dryRun"] != true || output["retentionDays"] != float64(180) {
				t.Fatalf("unexpected audit preview %v", output)
			}
		case core.HealthCheck:
			if output["status"] != "healthy" {
				t.Fatalf("unexpected probe %v", output)
			}
		case core.CleanupRuns:
			if output["retentionDays"] != float64(30) {
				t.Fatalf("unexpected history retention %v", output)
			}
		}
	}
	first()
	sessionID := tasks[core.CleanupSessions]
	request("PUT", "/scheduled-task/"+sessionID, `{"expectedVersion":1,"parameters":{"dryRun":false,"tokenBatchSize":2,"maxBatches":1}}`, "", 200)
	request("PUT", "/scheduled-task/"+tasks[core.HealthCheck]+"/status", `{"expectedVersion":1,"status":1}`, "", 200)
	result := await(trigger(sessionID))
	if result["deletedTokens"] != float64(2) || result["deletedSessions"] != float64(0) || result["stopReason"] != "max-batches" {
		t.Fatalf("unexpected cleanup %v", result)
	}
	checkTokens(1)
	if request("GET", "/scheduled-task/"+sessionID, "", "", 200)["status"] != float64(0) {
		t.Fatal("manual run enabled task")
	}
	var scheduledID string
	for deadline := time.Now().Add(18 * time.Second); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		err := pool.QueryRow(ctx, `SELECT id::text FROM scheduled_task_runs WHERE trigger_type='SCHEDULED' AND definition_version=2 AND status='SUCCESS' AND execution_key='scheduled:'||task_id::text||':v2:'||(extract(epoch FROM scheduled_at)*1000)::bigint::text LIMIT 1`).Scan(&scheduledID)
		if err == nil {
			break
		}
	}
	if scheduledID == "" || await(scheduledID)["status"] != "healthy" {
		t.Fatal("no scheduled health check at the planned instant")
	}
	second()
	// Leave a current-version job pending, then roll both processes back.
	// Use a disabled task to keep the test independent of the periodic tick.
	pending := trigger(tasks[core.CleanupRuns])
	stopAPI()
	stopPreviousAPI := startAPI(previous)
	defer stopPreviousAPI()
	stopPreviousWorker := startWorker(previous, "2")
	defer stopPreviousWorker()
	if await(pending)["retentionDays"] != float64(30) || await(scheduledID)["status"] != "healthy" {
		t.Fatal("restarted processes could not consume or read current-version jobs")
	}
	stopPreviousWorker()
	stopPreviousAPI()
	var active int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM snowflake_nodes WHERE owner_token IS NOT NULL").Scan(&active); err != nil || active != 0 {
		t.Fatal("node release", active, err)
	}
}

func freePort(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
}

func startProcess(t *testing.T, client *http.Client, c *exec.Cmd, probe string) func() {
	t.Helper()
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	stopped := false
	stop := func() {
		t.Helper()
		if stopped {
			return
		}
		stopped = true
		_ = c.Process.Signal(syscall.SIGTERM)
		select {
		case err := <-done:
			if err != nil {
				t.Error(c.Path, "shutdown", err)
			}
		case <-time.After(12 * time.Second):
			_ = c.Process.Kill()
			<-done
			t.Error("shutdown timed out")
		}
	}
	defer func() {
		if !stopped && t.Failed() {
			stop()
		}
	}()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		res, err := client.Get(probe)
		if err == nil {
			res.Body.Close()
			if res.StatusCode == 200 {
				return stop
			}
		}
		select {
		case err := <-done:
			stopped = true
			t.Fatal(c.Path, "exited before readiness", err)
		default:
		}
	}
	t.Fatal("process not ready", probe)
	return nil
}
