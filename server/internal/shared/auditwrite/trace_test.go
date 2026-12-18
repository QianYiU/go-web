package auditwrite

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"

	"go-web/server/internal/platform/logging"
)

func TestAuditFailureLogsRequestTrace(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	w := New(nil, failedID{})
	ctx := logging.ContextWithTrace(t.Context(), "request-41")
	w.Login(ctx, Login{User: Identity{Username: "private-account"}})
	w.Operation(ctx, Operation{URL: "/users?token=private-token"})
	w.Operation(t.Context(), Operation{})
	if w.FailureCount() != 3 {
		t.Fatalf("recorded %d failures", w.FailureCount())
	}
	for _, private := range []string{"private database error", "private-account", "private-token"} {
		if bytes.Contains(logs.Bytes(), []byte(private)) {
			t.Fatalf("audit log exposed %q", private)
		}
	}
	decoder := json.NewDecoder(&logs)
	for i, kind := range []string{"login", "operation", "operation"} {
		var entry map[string]any
		if err := decoder.Decode(&entry); err != nil {
			t.Fatal(err)
		}
		if entry["msg"] != "audit write failed" || entry["kind"] != kind || entry["total"] != float64(i+1) {
			t.Fatalf("unexpected audit log: %v", entry)
		}
		trace, hasTrace := entry["traceId"]
		if (i < 2 && trace != "request-41") || (i == 2 && hasTrace) {
			t.Fatalf("unexpected request trace: %v", entry)
		}
	}
}
