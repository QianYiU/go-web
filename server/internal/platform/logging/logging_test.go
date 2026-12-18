package logging

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go-web/server/internal/platform/config"
)

func TestFileRedactionAndPath(t *testing.T) {
	dir := t.TempDir()
	logger, err := New(config.Logging{Level: "info", Format: "json", Directory: dir, MaxSizeBytes: 1 << 20, RetentionDays: 14, Compress: true})
	if err != nil {
		t.Fatal(err)
	}
	logger.Info("request", "authorization", "Bearer secret", "password", "hidden", "path", "/api/user?token=secret", "traceId", "trace-1", "url", "https://user:pass@example.test/private?q=secret", "dsn", "postgres://user:pass@db/db", "details", map[string]any{"nested": map[string]any{"refreshToken": "nested-secret", "path": "/x?password=hidden"}}, "typed", map[string]string{"apiKey": "typed-secret"}, slog.Group("group", slog.String("verificationCode", "group-secret")))
	data, err := os.ReadFile(filepath.Join(dir, "combined.log"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	if strings.Contains(got, "Bearer secret") || strings.Contains(got, "hidden") || strings.Contains(got, "nested-secret") || strings.Contains(got, "typed-secret") || strings.Contains(got, "group-secret") || strings.Contains(got, "user:pass") || strings.Contains(got, "?token") || !strings.Contains(got, "trace-1") {
		t.Fatalf("unsafe log: %s", got)
	}
}

func TestRedactsGroupsBuffersAndCycles(t *testing.T) {
	dir := t.TempDir()
	logger, err := New(config.Logging{Directory: dir})
	if err != nil {
		t.Fatal(err)
	}
	cycle := map[string]any{}
	cycle["nested"] = cycle
	logger.Info("request", slog.Group("Cookie", "session", "private-session"), "body", []byte("private"), "cycle", cycle)
	b, err := os.ReadFile(filepath.Join(dir, "combined.log"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	if strings.Contains(got, "private-session") || !strings.Contains(got, "[truncated]") || !strings.Contains(got, `"body":"[redacted]"`) {
		t.Fatalf("unexpected log: %s", got)
	}
}
