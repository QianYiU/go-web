package httpx

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgconn"
)

// OperationMeta deliberately excludes field values and response bodies.
type OperationMeta struct {
	BodyKeys      []string
	Returned      bool
	ResultID      string
	captureResult bool
	errorName     string
}

const operationKey = "httpx.operation"

func TrackOperation(c *gin.Context, captureResult bool) *OperationMeta {
	meta := &OperationMeta{captureResult: captureResult}
	c.Set(operationKey, meta)
	return meta
}

// ErrorName reports a fixed exception category before deferred HTTP errors
// reach the response mapper. No driver or request details are retained.
func (m *OperationMeta) ErrorName(c *gin.Context) string {
	if last := c.Errors.Last(); last != nil {
		return operationErrorName(last.Err, false)
	}
	if m.errorName != "" {
		return m.errorName
	}
	return "Error"
}

func recordOperationError(c *gin.Context, err *APIError) {
	if v, ok := c.Get(operationKey); ok {
		v.(*OperationMeta).errorName = operationErrorName(err, true)
	}
}

func operationErrorName(err error, immediate bool) string {
	// Drizzle 0.45 wraps query failures in a JavaScript Error whose name
	// stays "Error" even when the HTTP exception filter maps its status.
	var postgres *pgconn.PgError
	var apiErr *APIError
	if errors.As(err, &postgres) || !errors.As(err, &apiErr) {
		return "Error"
	}
	switch apiErr.Code {
	case http.StatusBadRequest:
		if immediate || len(apiErr.Errors) > 0 {
			return "BadRequestException"
		}
		return "BusinessException"
	case http.StatusUnauthorized:
		return "UnauthorizedException"
	case http.StatusForbidden:
		return "ForbiddenException"
	case http.StatusNotFound:
		return "NotFoundException"
	case http.StatusConflict:
		return "ConflictException"
	case http.StatusRequestEntityTooLarge:
		return "PayloadTooLargeException"
	case http.StatusUnsupportedMediaType:
		return "UnsupportedMediaTypeException"
	case http.StatusTooManyRequests:
		return "TooManyRequestsException"
	case http.StatusServiceUnavailable:
		return "ServiceUnavailableException"
	default:
		return "Error"
	}
}

func recordFields(c *gin.Context, raw []byte) {
	operation, audit := c.Get(operationKey)
	access := accessLogMeta(c)
	if access != nil && access.development {
		if fields, ok := decodeLogObject(raw); ok {
			access.request["body"] = fields
			if audit {
				operation.(*OperationMeta).BodyKeys = slices.Sorted(maps.Keys(fields))
			}
		}
		return
	}
	if access != nil && len(raw) > 16<<10 {
		access.request["bodyOmitted"] = "too large"
		access = nil
	}
	if !audit && access == nil {
		return
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return
	}
	if audit {
		operation.(*OperationMeta).BodyKeys = slices.Sorted(maps.Keys(fields))
	}
	if access != nil {
		access.request["body"] = parameterSummary(fields, func(raw json.RawMessage) string {
			if len(raw) > 32 {
				return ""
			}
			return string(raw)
		})
	}
}

func recordResult(c *gin.Context, data any) {
	v, ok := c.Get(operationKey)
	if !ok {
		return
	}
	meta := v.(*OperationMeta)
	if !meta.captureResult {
		return
	}
	meta.Returned = data != nil
	var result struct {
		ID string `json:"id"`
	}
	if raw, err := json.Marshal(data); err == nil && json.Unmarshal(raw, &result) == nil {
		meta.ResultID = result.ID
	}
}
