package httpx

import (
	"log/slog"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"go-web/server/internal/platform/logging"
)

const accessKey = "httpx.access"

type accessMeta struct {
	development       bool
	request, response map[string]any
}

func accessLogMeta(c *gin.Context) *accessMeta {
	v, _ := c.Get(accessKey)
	meta, _ := v.(*accessMeta)
	return meta
}

// Route parameters can contain private file names, session IDs and config keys.
func logPath(c *gin.Context) string {
	if path := c.FullPath(); path != "" {
		return path
	}
	return "[unmatched]"
}

// AccessLog defaults to summaries outside the development environment.
func AccessLog(logger *slog.Logger, environment string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if logger == nil {
			c.Next()
			return
		}
		start := time.Now()
		meta := &accessMeta{
			development: environment == "development",
			request:     gin.H{"contentLength": c.Request.ContentLength},
			response:    gin.H{},
		}
		c.Set(accessKey, meta)
		if meta.development {
			// Don't retain the decoded payloads in Gin's context pool.
			defer c.Set(accessKey, nil)
			if !strings.HasSuffix(c.FullPath(), "/:fileName") {
				original := c.Writer
				c.Writer = &developmentWriter{ResponseWriter: original, meta: meta}
				defer func() { c.Writer = original }()
			}
		}
		c.Next()
		elapsed := time.Since(start)
		status := c.Writer.Status()
		level := slog.LevelInfo
		if status >= 500 {
			level = slog.LevelError
		} else if status >= 400 {
			level = slog.LevelWarn
		}
		if !logger.Enabled(c.Request.Context(), level) {
			return
		}

		switch kind := c.ContentType(); kind {
		case "application/json", "multipart/form-data", "application/x-www-form-urlencoded", "application/octet-stream":
			meta.request["contentType"] = kind
		}
		if meta.development {
			meta.developmentParams(c)
		} else {
			meta.summaryParams(c)
		}
		meta.response["bytes"] = max(0, c.Writer.Size())
		if kind, _, _ := strings.Cut(c.Writer.Header().Get("Content-Type"), ";"); kind != "" {
			meta.response["contentType"] = kind
		}
		var request, response any = meta.request, meta.response
		if meta.development {
			request = logging.HTTPFields(meta.request, logPath(c))
			response = logging.HTTPFields(meta.response, logPath(c))
		}
		logger.LogAttrs(c.Request.Context(), level, "HTTP request",
			slog.String("traceId", TraceID(c)), slog.String("method", c.Request.Method),
			slog.String("path", logPath(c)), slog.Int("status", status),
			slog.Duration("duration", elapsed), slog.Float64("durationMs", float64(elapsed)/float64(time.Millisecond)),
			slog.Any("request", request), slog.Any("response", response))
	}
}

func (meta *accessMeta) summaryParams(c *gin.Context) {
	for _, key := range []string{"id", "typeId"} {
		if val := c.Param(key); val != "" {
			if _, err := ParseID(val); err == nil {
				meta.request[key] = val
			}
		}
	}
	if len(c.Request.URL.RawQuery) > 4096 {
		meta.request["queryOmitted"] = "too large"
	} else if c.Request.URL.RawQuery != "" {
		meta.request["query"] = parameterSummary(c.Request.URL.Query(), func(values []string) string {
			if len(values) != 1 {
				return ""
			}
			return values[0]
		})
	}
}

// Keys are client input too. Keep a fixed vocabulary and never copy unknown
// keys, free text, nested objects or arrays into the log.
func knownParameter(key string) bool {
	switch key {
	case "page", "pageSize", "keyword", "order", "orderBy", "includeAccess",
		"id", "userId", "deptId", "parentId", "taskId", "typeId", "dictTypeId",
		"status", "type", "version", "expectedVersion", "enabled", "disabled", "sort",
		"username", "email", "password", "oldPassword", "verificationCode", "rememberMe",
		"nickname", "avatar", "phone", "gender", "remark", "roleIds", "positionIds",
		"menuIds", "permissionIds", "name", "title", "code", "key", "value", "content",
		"description", "handlerKey", "parameters", "cronExpression", "timezone", "timeoutMs",
		"fileName", "fileHash", "fileSize", "uploadId":
		return true
	}
	return false
}

func parameterSummary[T any](fields map[string]T, scalar func(T) string) gin.H {
	out := gin.H{}
	omitted := 0
	for key, field := range fields {
		if !knownParameter(key) {
			omitted++
			continue
		}
		out[key] = "[redacted]"
		value := scalar(field)
		switch key {
		case "page", "pageSize", "status", "version", "expectedVersion", "sort", "timeoutMs", "fileSize":
			if n, err := strconv.ParseUint(value, 10, 53); err == nil {
				out[key] = n
			}
		case "id", "userId", "deptId", "parentId", "taskId", "typeId", "dictTypeId":
			if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
				value = value[1 : len(value)-1]
			}
			if _, err := ParseID(value); err == nil {
				out[key] = value
			}
		case "includeAccess", "rememberMe", "disabled", "enabled":
			if value == "true" || value == "false" {
				out[key] = value == "true"
			}
		case "order":
			if value == "asc" || value == "desc" {
				out[key] = value
			}
		case "orderBy":
			switch value {
			case "id", "createdAt", "updatedAt", "status", "name", "username", "sort":
				out[key] = value
			}
		}
	}
	if omitted > 0 {
		out["omittedFields"] = omitted
	}
	return out
}

// Never marshal a second copy of a response or walk its rows. The common
// page DTOs and resource summaries expose only these tagged scalar fields.
func resultSummary(data any) any {
	v := reflect.Indirect(reflect.ValueOf(data))
	switch v.Kind() {
	case reflect.Invalid:
		return nil
	case reflect.Slice, reflect.Array:
		return gin.H{"count": v.Len()}
	case reflect.Struct:
		out := gin.H{}
		for _, name := range []string{"ID", "Status", "Size", "List", "Total", "Page", "PageSize", "TotalPages", "DeletedCount", "HasMore", "NeedUpload"} {
			f, ok := v.Type().FieldByName(name)
			if !ok {
				continue
			}
			field, err := v.FieldByIndexErr(f.Index)
			if err != nil {
				continue
			}
			key, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			switch key {
			case "id":
				if field.Kind() == reflect.String {
					if _, err := ParseID(field.String()); err == nil {
						out[key] = field.String()
					}
				}
			case "list":
				if field.Kind() == reflect.Slice {
					out["count"] = field.Len()
				}
			case "status", "size", "total", "page", "pageSize", "totalPages", "deletedCount":
				if field.CanInt() {
					out[key] = field.Int()
				}
			case "hasMore", "needUpload":
				if field.Kind() == reflect.Bool {
					out[key] = field.Bool()
				}
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return "[redacted]"
}

func errorSummary(status int, message string, fields []FieldError) gin.H {
	out := gin.H{"success": false, "status": -1, "reason": logReason(status, message)}
	if len(fields) > 0 {
		out["errorCount"] = len(fields)
		var names []string
		for _, e := range fields[:min(8, len(fields))] {
			if knownParameter(e.Field) {
				names = append(names, e.Field)
			}
		}
		if len(names) > 0 {
			out["invalidFields"] = names
		}
	}
	return out
}

// Even public errors can interpolate user input (e.g. an invalid timezone).
func logReason(status int, message string) string {
	switch message {
	case "Missing authentication token", "Invalid or expired access token", "Invalid or revoked session",
		"Missing refresh token", "Invalid refresh token", "Invalid credentials", "Invalid password",
		"Credentials changed; try signing in again", "Invalid or expired verification code",
		"Insufficient role permissions", "Insufficient permissions", "Authentication unavailable",
		"Validation failed", "Invalid ID", "Invalid JSON body", "Invalid request body",
		"Request body must be an object", "Content-Type must be application/json",
		"Request body is too large", "Could not read request body", "Request body timed out",
		"Too many login attempts. Try again later.", "Too many requests", "Origin not allowed",
		"Rate limiting is temporarily unavailable", "Database operation timed out",
		"Application dependencies are unavailable", "A record with the same unique value already exists",
		"This record is still referenced by another record":
		return message
	}
	return http.StatusText(status)
}
