package core

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestHandlerParameters(t *testing.T) {
	h := Handlers()
	if len(h) != 4 {
		t.Fatal("missing handler metadata")
	}
	seen := map[string]bool{}
	for _, handler := range h {
		raw, err := json.Marshal(handler.ParameterExample)
		if err != nil || seen[handler.Key] {
			t.Fatal(handler.Key, err)
		}
		seen[handler.Key] = true
		if _, err := Parameters(handler.Key, raw); err != nil {
			t.Fatal(err)
		}
	}
	for key, want := range map[string]string{
		CleanupLogs:     `{"batchSize":500,"dryRun":true,"maxBatches":100,"retentionDays":180}`,
		CleanupSessions: `{"dryRun":true,"maxBatches":100,"retentionDays":30,"sessionBatchSize":25,"tokenBatchSize":100}`,
		CleanupRuns:     `{"retentionDays":30}`, HealthCheck: "{}",
	} {
		got, err := Parameters(key, nil)
		if err != nil || string(got) != want {
			t.Fatal(key, string(got), err)
		}
	}
	for _, tc := range [][2]string{
		{"bad", "{}"}, {HealthCheck, `{"x":1}`}, {HealthCheck, `null`}, {CleanupRuns, `[]`},
		{CleanupLogs, `{"retentionDays":179}`}, {CleanupSessions, `{"dryRun":"false"}`},
		{CleanupSessions, `{"tokenBatchSize":501}`}, {CleanupSessions, `{"maxBatches":0}`},
		{CleanupRuns, `{"retentionDays":1.5}`}, {CleanupLogs, `{"x":1}`},
	} {
		if _, err := Parameters(tc[0], []byte(tc[1])); err == nil {
			t.Error("accepted", tc)
		}
	}
	atLimit := `{"x":"` + strings.Repeat("a", MaxParameters-8) + `"}`
	if _, err := Parameters(CleanupRuns, []byte(atLimit)); err != nil {
		t.Fatal(err)
	}
	if _, err := Parameters(CleanupRuns, []byte(strings.Replace(atLimit, "a", "甲", 1))); err == nil {
		t.Error("ignored UTF-8 size")
	}
}
