package httpx

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"go-web/server/internal/platform/logging"
)

type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}
type APIError struct {
	Code    int          `json:"-"`
	Message string       `json:"message"`
	Errors  []FieldError `json:"errors,omitempty"`
	Data    any          `json:"data,omitempty"`
	Cause   error        `json:"-"`
}

func (e *APIError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

func (e *APIError) Unwrap() error { return e.Cause }

func TraceID(c *gin.Context) string {
	return logging.TraceID(c.Request.Context())
}

// Trace installs one bounded, printable request ID for the whole request.
func Trace() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := strings.TrimSpace(c.GetHeader("X-Trace-Id"))
		if id == "" {
			id = strings.TrimSpace(c.GetHeader("X-Request-Id"))
		}
		if len(id) > 128 || !printableID(id) {
			id = uuid.NewString()
		}
		c.Request = c.Request.WithContext(logging.ContextWithTrace(c.Request.Context(), id))
		c.Header("X-Trace-Id", id)
		c.Next()
	}
}
func printableID(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < 33 || r > 126 {
			return false
		}
	}
	return true
}

func Success(c *gin.Context, status int, data any) {
	recordResult(c, data)
	c.JSON(status, gin.H{"success": true, "status": 0, "message": "Success", "data": data, "timestamp": now(), "traceId": TraceID(c)})
}

// Error emits only the public APIError fields and never copies an arbitrary
// underlying error into a client response.
func Error(c *gin.Context, e *APIError) {
	if e == nil {
		e = &APIError{Code: http.StatusInternalServerError, Message: "Internal server error"}
	}
	recordOperationError(c, e)
	status := e.Code
	if status < 400 || status > 599 {
		status = http.StatusInternalServerError
	}
	message := e.Message
	if message == "" {
		message = http.StatusText(status)
	}
	body := gin.H{"success": false, "status": -1, "message": message, "timestamp": now(), "traceId": TraceID(c), "path": c.Request.URL.Path}
	if len(e.Errors) > 0 {
		body["errors"] = e.Errors
	}
	if e.Data != nil {
		body["data"] = e.Data
	}
	c.AbortWithStatusJSON(status, body)
}
func now() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") }

func FromError(err error, production bool) *APIError {
	if err == nil {
		return nil
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		copy := *apiErr
		if production && copy.Code == http.StatusInternalServerError {
			copy.Message = "Internal server error"
			copy.Errors = nil
			copy.Data = nil
		}
		return &copy
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return &APIError{Code: 409, Message: "A record with the same unique value already exists"}
		case "23503", "23001":
			return &APIError{Code: 409, Message: "This record is still referenced by another record"}
		case "57014":
			return &APIError{Code: 503, Message: "Database operation timed out"}
		}
	}
	return &APIError{Code: 500, Message: "Internal server error"}
}

// Errors converts an error added with c.Error into the public envelope after
// the handler chain. Handlers may also call Error directly for expected errors.
func Errors(logger *slog.Logger, production bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()
		if len(c.Errors) == 0 || c.Writer.Written() {
			return
		}
		last := c.Errors.Last()
		mapped := FromError(last.Err, production)
		if logger != nil {
			level := slog.LevelWarn
			if mapped.Code >= 500 {
				level = slog.LevelError
			}
			logger.LogAttrs(c.Request.Context(), level, "HTTP error", slog.String("traceId", TraceID(c)), slog.String("method", c.Request.Method), slog.String("path", logPath(c)), slog.Int("status", mapped.Code))
		}
		Error(c, mapped)
	}
}

// Recovery converts a panic to the standard envelope without logging panic
// values, which may contain credentials or SQL text.
func Recovery(logger *slog.Logger, production bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if recovered := recover(); recovered != nil {
				if logger != nil {
					logger.ErrorContext(c.Request.Context(), "HTTP panic", "traceId", TraceID(c), "method", c.Request.Method, "path", logPath(c))
				}
				if !c.Writer.Written() {
					Error(c, FromError(fmt.Errorf("panic"), production))
				} else {
					c.Abort()
				}
			}
		}()
		c.Next()
	}
}

// Private downloads must not expose the stored file name in request logs.
func logPath(c *gin.Context) string {
	if strings.HasSuffix(c.FullPath(), "/:fileName") {
		return c.FullPath()
	}
	return c.Request.URL.Path
}

// AccessLog records only method, path, status, duration and trace ID.
func AccessLog(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		if logger == nil {
			return
		}
		level := slog.LevelInfo
		if c.Writer.Status() >= 500 {
			level = slog.LevelError
		} else if c.Writer.Status() >= 400 {
			level = slog.LevelWarn
		}
		logger.LogAttrs(c.Request.Context(), level, "HTTP request", slog.String("traceId", TraceID(c)), slog.String("method", c.Request.Method), slog.String("path", logPath(c)), slog.Int("status", c.Writer.Status()), slog.Duration("duration", time.Since(start)))
	}
}

func CORS(origins []string) gin.HandlerFunc {
	allowed := make(map[string]bool, len(origins))
	wildcard := false
	for _, origin := range origins {
		if origin == "*" {
			wildcard = true
		}
		allowed[origin] = true
	}
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin == "" {
			c.Next()
			return
		}
		if !allowed[origin] && !wildcard {
			if c.Request.Method == http.MethodOptions {
				Error(c, &APIError{Code: http.StatusForbidden, Message: "Origin not allowed"})
				return
			}
			c.Next()
			return
		}
		c.Header("Vary", "Origin")
		if !wildcard && allowed[origin] && origin != "*" {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Access-Control-Allow-Credentials", "true")
		} else {
			c.Header("Access-Control-Allow-Origin", "*")
		}
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Trace-Id, X-Request-Id, Idempotency-Key")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

// BindJSON decodes a single JSON value. strict rejects unknown fields;
// permissive decoding drops them to match the corresponding Nest DTO style.
func BindJSON(c *gin.Context, dst any, strict bool) bool {
	if c.Request.Body == nil {
		Error(c, &APIError{Code: 400, Message: "Invalid JSON body"})
		return false
	}
	mediaType, _, mimeErr := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if mimeErr != nil || mediaType != "application/json" {
		Error(c, &APIError{Code: 415, Message: "Content-Type must be application/json"})
		return false
	}
	reader := io.LimitReader(c.Request.Body, 1<<20+1)
	raw, err := io.ReadAll(reader)
	if err != nil {
		var timeout net.Error
		if errors.As(err, &timeout) && timeout.Timeout() {
			Error(c, &APIError{Code: http.StatusRequestTimeout, Message: "Request body timed out"})
			return false
		}
		Error(c, &APIError{Code: 400, Message: "Could not read request body"})
		return false
	}
	if len(raw) > 1<<20 {
		Error(c, &APIError{Code: 413, Message: "Request body is too large"})
		return false
	}
	if trimmed := bytes.TrimSpace(raw); len(trimmed) == 0 || trimmed[0] != '{' {
		Error(c, &APIError{Code: 400, Message: "Request body must be an object"})
		return false
	}
	recordFields(c, raw)
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if strict {
		decoder.DisallowUnknownFields()
	}
	if err := decoder.Decode(dst); err != nil {
		Error(c, &APIError{Code: 400, Message: "Invalid request body", Errors: []FieldError{{Field: "", Message: "Invalid JSON value or field"}}})
		return false
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		Error(c, &APIError{Code: 400, Message: "Invalid request body"})
		return false
	}
	return true
}

func ParseID(s string) (int64, error) {
	if len(s) < 1 || len(s) > 19 {
		return 0, fmt.Errorf("ID must be a decimal integer between 1 and 9223372036854775807")
	}
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			return 0, fmt.Errorf("ID must be a decimal integer between 1 and 9223372036854775807")
		}
	}
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil || id < 1 {
		return 0, fmt.Errorf("ID must be a decimal integer between 1 and 9223372036854775807")
	}
	return id, nil
}

// SafePath removes query and fragment text from a URL before logging.
func SafePath(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return strings.Split(rawURL, "?")[0]
	}
	return u.Path
}
