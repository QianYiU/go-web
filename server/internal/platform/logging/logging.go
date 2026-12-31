package logging

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"go-web/server/internal/platform/config"
	"gopkg.in/natefinch/lumberjack.v2"
)

var keyNormalizer = strings.NewReplacer("-", "", "_", "", " ", "")

// New creates a structured logger. File output is optional; lumberjack rotates
// by size, removes expired archives and compresses archives when configured.
func New(cfg config.Logging) (*slog.Logger, error) {
	var level slog.Level
	switch cfg.Level {
	case "", "info":
		level = slog.LevelInfo
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	default:
		return nil, fmt.Errorf("invalid log level")
	}
	var writers []io.Writer
	if cfg.Console {
		writers = append(writers, os.Stdout)
	}
	if cfg.Directory != "" {
		if err := os.MkdirAll(cfg.Directory, 0700); err != nil {
			return nil, fmt.Errorf("create log directory: %w", err)
		}
		maxMB := (cfg.MaxSizeBytes + (1 << 20) - 1) / (1 << 20)
		if maxMB < 1 {
			maxMB = 1
		}
		writers = append(writers, &lumberjack.Logger{Filename: filepath.Join(cfg.Directory, "combined.log"), MaxSize: maxMB, MaxAge: cfg.RetentionDays, MaxBackups: 0, Compress: cfg.Compress, LocalTime: false})
	}
	if len(writers) == 0 {
		return nil, fmt.Errorf("logging requires console or file output")
	}
	options := &slog.HandlerOptions{Level: level, ReplaceAttr: redactAttr}
	var handler slog.Handler
	if cfg.Format == "text" {
		handler = slog.NewTextHandler(io.MultiWriter(writers...), options)
	} else if cfg.Format == "" || cfg.Format == "json" {
		handler = slog.NewJSONHandler(io.MultiWriter(writers...), options)
	} else {
		return nil, fmt.Errorf("invalid log format")
	}
	return slog.New(handler), nil
}

func redactAttr(groups []string, attr slog.Attr) slog.Attr {
	for _, parent := range groups {
		k := strings.ToLower(keyNormalizer.Replace(parent))
		if sensitiveKey(k) || redactValue(k) {
			return slog.String(attr.Key, "******")
		}
	}
	key := strings.ToLower(keyNormalizer.Replace(attr.Key))
	if sensitiveKey(key) {
		return slog.String(attr.Key, "******")
	}
	if redactValue(key) {
		return slog.String(attr.Key, "[redacted]")
	}
	if key == "url" || key == "path" || key == "requesturi" {
		v := attr.Value.Resolve()
		if v.Kind() == slog.KindString {
			return slog.String(attr.Key, safeURL(v.String()))
		}
	}
	if attr.Value.Kind() == slog.KindAny {
		// The HTTP projection already sanitized the JSON tree. The generic
		// cycle guard would otherwise truncate nested menus and page data.
		if _, ok := attr.Value.Any().(httpFields); ok {
			return attr
		}
		attr.Value = slog.AnyValue(sanitizeAny(attr.Value.Any(), 0))
	}
	return attr
}

func sensitiveKey(key string) bool {
	return key == "authorization" || key == "cookie" || key == "setcookie" || key == "apikey" || key == "verificationcode" || strings.Contains(key, "password") || strings.HasSuffix(key, "secret") || strings.HasSuffix(key, "token") || strings.Contains(key, "credential")
}

func safeURL(raw string) string {
	base := strings.SplitN(strings.SplitN(raw, "?", 2)[0], "#", 2)[0]
	if scheme := strings.Index(base, "://"); scheme >= 0 {
		start := scheme + 3
		end := strings.IndexByte(base[start:], '/')
		if end < 0 {
			end = len(base) - start
		}
		authority := base[start : start+end]
		if at := strings.LastIndexByte(authority, '@'); at >= 0 {
			base = base[:start] + base[start+at+1:]
		}
	}
	return base
}

func redactValue(key string) bool {
	return key == "dsn" || key == "databaseurl" || key == "connectionstring" || key == "error" || key == "err"
}

// Bound recursion on cyclic log attributes. Avoid serializing arbitrary errors,
// byte buffers and unknown structs, which can carry private fields.
func sanitizeAny(v any, depth int) any {
	if depth >= 8 {
		return "[truncated]"
	}
	if _, ok := v.(error); ok {
		return "[redacted]"
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String {
			return "[redacted]"
		}
		out := make(map[string]any, rv.Len())
		for iter := rv.MapRange(); iter.Next(); {
			key := iter.Key().String()
			out[key] = sanitizeEntry(key, iter.Value().Interface(), depth+1)
		}
		return out
	case reflect.Slice, reflect.Array:
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			return "[redacted]"
		}
		out := make([]any, rv.Len())
		for i := range out {
			out[i] = sanitizeAny(rv.Index(i).Interface(), depth+1)
		}
		return out
	case reflect.Struct, reflect.Pointer:
		return "[redacted]"
	}
	return v
}

func sanitizeEntry(k string, item any, depth int) any {
	key := strings.ToLower(keyNormalizer.Replace(k))
	if sensitiveKey(key) || redactValue(key) {
		return "******"
	}
	if key == "url" || key == "path" || key == "requesturi" {
		if s, ok := item.(string); ok {
			return safeURL(s)
		}
	}
	return sanitizeAny(item, depth)
}

// WithTrace places the HTTP trace ID on application logs emitted in a request.
func WithTrace(logger *slog.Logger, traceID string) *slog.Logger {
	if logger == nil {
		return nil
	}
	return logger.With("traceId", traceID)
}
