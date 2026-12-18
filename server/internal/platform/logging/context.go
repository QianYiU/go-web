package logging

import (
	"context"
	"log/slog"
)

type traceKey struct{}

// ContextWithTrace propagates a trace ID already selected by the HTTP layer.
func ContextWithTrace(ctx context.Context, traceID string) context.Context {
	return context.WithValue(ctx, traceKey{}, traceID)
}

// TraceID returns an empty string for contexts outside a traced request.
func TraceID(ctx context.Context) string {
	id, _ := ctx.Value(traceKey{}).(string)
	return id
}

// FromContext returns the application logger with the request's trace ID, if any.
func FromContext(ctx context.Context) *slog.Logger {
	logger := slog.Default()
	if id := TraceID(ctx); id != "" {
		return WithTrace(logger, id)
	}
	return logger
}
