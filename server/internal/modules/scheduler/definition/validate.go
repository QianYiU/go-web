package definition

import (
	"math"
	"strings"

	"github.com/gin-gonic/gin"

	"go-web/server/internal/shared/adminform"
	"go-web/server/internal/shared/httpx"
)

func bindPatch(c *gin.Context, create, statusOnly bool) (Patch, bool) {
	var o adminform.Object
	if !httpx.BindJSON(c, &o, false) {
		return Patch{}, false
	}
	patch, err := parsePatch(o, create, statusOnly)
	if err != nil {
		httpx.Fail(c, err)
		return Patch{}, false
	}
	return patch, true
}

func parsePatch(o adminform.Object, create, statusOnly bool) (Patch, error) {
	var input Patch
	var err error
	if !create {
		version, err := bodyInt(o, "expectedVersion", 1, math.MaxInt32)
		if err != nil || version == nil {
			return input, adminform.Invalid("expectedVersion", "Expected a positive integer")
		}
		input.ExpectedVersion = *version
	}
	input.Status, err = o.Int("status", 0, 1)
	if err != nil {
		return input, err
	}
	if statusOnly {
		if input.Status == nil {
			return input, adminform.Invalid("status", "Required")
		}
		return input, nil
	}
	if input.Name, err = trimmed(o, "name", 100, create); err != nil {
		return input, err
	}
	if input.HandlerKey, err = trimmed(o, "handlerKey", 100, create); err != nil {
		return input, err
	}
	if input.CronExpression, input.Timezone, err = scheduleFields(o, create); err != nil {
		return input, err
	}
	if input.Description, err = o.String("description"); err != nil {
		return input, err
	}
	if input.Description != nil && httpx.Length(*input.Description) > 1000 {
		return input, adminform.Invalid("description", "Must be at most 1000 characters")
	}
	input.Parameters = o["parameters"]
	input.TimeoutMs, err = bodyInt(o, "timeoutMs", 1000, 3600000)
	return input, err
}

func scheduleFields(o adminform.Object, required bool) (*string, *string, error) {
	cron, err := trimmed(o, "cronExpression", 100, required)
	if err != nil {
		return nil, nil, err
	}
	zone, err := trimmed(o, "timezone", 64, required)
	return cron, zone, err
}

func trimmed(o adminform.Object, field string, maxLength int, required bool) (*string, error) {
	value, err := o.String(field)
	if err != nil {
		return nil, err
	}
	if value == nil {
		if required {
			return nil, adminform.Invalid(field, "Required")
		}
		return nil, nil
	}
	s := strings.TrimSpace(*value)
	if s == "" || httpx.Length(s) > maxLength {
		return nil, adminform.Invalid(field, "Invalid string length")
	}
	return &s, nil
}

func bodyInt(o adminform.Object, field string, min, max int32) (*int32, error) {
	if raw := o[field]; len(raw) != 0 && raw[0] != '-' && (raw[0] < '0' || raw[0] > '9') {
		return nil, adminform.Invalid(field, "Expected an integer")
	}
	return o.Int(field, min, max)
}
