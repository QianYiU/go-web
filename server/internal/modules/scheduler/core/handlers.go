package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"unicode/utf8"
)

const (
	HealthCheck      = "system.health-check"
	CleanupRuns      = "scheduler.cleanup-runs"
	CleanupSessions  = "auth.cleanup-sessions"
	CleanupLogs      = "audit.cleanup-logs"
	MaxParameters    = 16 * 1024
	DefaultTimeoutMs = 300000
)

type HandlerMetadata struct {
	Key              string         `json:"key"`
	Name             string         `json:"name"`
	Description      string         `json:"description"`
	ParameterExample map[string]any `json:"parameterExample"`
}

func Handlers() []HandlerMetadata {
	return []HandlerMetadata{
		{HealthCheck, "System health check", "Checks PostgreSQL and Redis connectivity.", map[string]any{}},
		{CleanupRuns, "Scheduled task run cleanup", "Deletes terminal execution records older than the retention period.", map[string]any{"retentionDays": 30}},
		{CleanupSessions, "Expired authentication session cleanup", "Previews or removes retained expired/revoked sessions in bounded batches.", map[string]any{"retentionDays": 30, "dryRun": true}},
		{CleanupLogs, "Expired ordinary and login log cleanup", "Retains security audit permanently and all other logs for at least 180 days. Requires both log deletion permissions.", map[string]any{"retentionDays": 180, "dryRun": true, "batchSize": 500, "maxBatches": 100}},
	}
}

type intParam struct{ min, max, fallback int }

var rules = map[string]map[string]intParam{
	HealthCheck:     {},
	CleanupRuns:     {"retentionDays": {1, 3650, 30}},
	CleanupSessions: {"retentionDays": {1, 3650, 30}, "tokenBatchSize": {1, 500, 100}, "sessionBatchSize": {1, 100, 25}, "maxBatches": {1, 1000, 100}},
	CleanupLogs:     {"retentionDays": {180, 3650, 180}, "batchSize": {1, 500, 500}, "maxBatches": {1, 100, 100}},
}

// Parameters validates a JSON object and materializes defaults before it is
// recorded. Missing input means {}, while explicit null is invalid.
func Parameters(key string, raw json.RawMessage) (json.RawMessage, error) {
	fields, ok := rules[key]
	if !ok {
		return nil, fmt.Errorf("unknown scheduled task handler: %s", key)
	}
	if raw == nil {
		raw = json.RawMessage("{}")
	}
	var input map[string]any
	if !utf8.Valid(raw) || json.Unmarshal(raw, &input) != nil || input == nil {
		return nil, errors.New("task parameters must be a JSON object")
	}
	var encoded bytes.Buffer
	enc := json.NewEncoder(&encoded)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(input); err != nil || encoded.Len()-1 > MaxParameters {
		return nil, errors.New("task parameters must not exceed 16 KiB")
	}
	out := make(map[string]any)
	for name, rule := range fields {
		v, exists := input[name]
		if !exists {
			out[name] = rule.fallback
			continue
		}
		n, ok := v.(float64)
		if !ok || n < float64(rule.min) || n > float64(rule.max) || float64(int(n)) != n {
			return nil, fmt.Errorf("%s must be an integer between %d and %d", name, rule.min, rule.max)
		}
		out[name] = int(n)
		delete(input, name)
	}
	if key == CleanupSessions || key == CleanupLogs {
		out["dryRun"] = true
		if v, ok := input["dryRun"]; ok {
			b, ok := v.(bool)
			if !ok {
				return nil, errors.New("dryRun must be a boolean")
			}
			out["dryRun"] = b
			delete(input, "dryRun")
		}
	}
	// The original cleanup-runs schema strips unrecognized keys. The other
	// handlers reject them, including health-check's empty object.
	if len(input) > 0 && key != CleanupRuns {
		return nil, fmt.Errorf("unknown parameters for %s", key)
	}
	return json.Marshal(out)
}
