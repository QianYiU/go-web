//go:build browser

package e2e

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"go-web/server/internal/modules/scheduler/core"
	"go-web/server/internal/testutil"
)

// TestBrowser uses the development seed in an isolated schema. Only the
// loopback API URL, never the test database credentials, goes to Vite.
func TestBrowser(t *testing.T) {
	bin := os.Getenv("GO_WEB_TEST_BIN")
	if bin == "" {
		t.Fatal("run make test-browser")
	}
	pool := testutil.NewPostgres(t)
	prefix, redis := testutil.ProcessRedis(t, core.QueueName)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	dir := t.TempDir()
	command := func(name string, options ...string) *exec.Cmd {
		c := exec.CommandContext(ctx, filepath.Join(bin, name))
		c.Dir = dir
		c.Env = append([]string{
			"DATABASE_URL=" + testutil.PostgresDSN(t, pool), "APP_ENV=development",
			"REDIS_ADDR=" + redis.Addr, "REDIS_PASSWORD=" + redis.Password, "REDIS_PREFIX=" + prefix,
			"REDIS_DB=" + os.Getenv("GO_WEB_TEST_REDIS_DB"), "ASYNQ_REDIS_DB=" + strconv.Itoa(redis.DB),
		}, options...)
		return c
	}
	if err := command("seed").Run(); err != nil {
		t.Fatal("seed", err)
	}
	client := http.Client{Timeout: 4 * time.Second}
	defer client.CloseIdleConnections()
	host := "127.0.0.1:" + freePort(t)
	api := command("api", "HTTP_ADDR="+host, "JWT_SECRET="+uuid.NewString(), "JWT_REFRESH_SECRET="+uuid.NewString())
	stopAPI := startProcess(t, &client, api, "http://"+host+"/api/health/readiness")
	defer stopAPI()
	port := freePort(t)
	stopWorker := startProcess(t, &client, command("worker", "WORKER_HEALTH_PORT="+port), "http://127.0.0.1:"+port+"/ready")
	defer stopWorker()

	test := exec.CommandContext(ctx, "node", "tests/browser.mjs")
	test.Dir = filepath.Join(bin, "..", "..", "web")
	test.Env = []string{"VITE_API_BASE_URL=http://" + host, "VITE_APP_ROUTER_MODE=backend", "VITE_APP_USE_MOCK=false",
		"VITE_API_PREFIX_URL=/api", "VITE_APP_PUBLIC_PATH=/", "VITE_APP_DEFAULT_ROUTE=/workbench"}
	for _, key := range []string{"PATH", "HOME", "TMPDIR", "GO_WEB_CHROME"} {
		if value := os.Getenv(key); value != "" {
			test.Env = append(test.Env, key+"="+value)
		}
	}
	test.Stdout, test.Stderr = os.Stdout, os.Stderr
	if err := test.Run(); err != nil {
		t.Fatal("browser", err)
	}
}
