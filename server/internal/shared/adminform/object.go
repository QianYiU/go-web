// Package adminform decodes the common administrative request fields without
// losing the distinction between a missing field, null, and a zero value.
package adminform

import (
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"

	"go-web/server/internal/shared/httpx"
)

type Object map[string]json.RawMessage

func Invalid(field, message string) *httpx.APIError {
	return &httpx.APIError{Code: http.StatusBadRequest, Message: "Validation failed",
		Errors: []httpx.FieldError{{Field: field, Message: message}}}
}

func (o Object) String(key string) (*string, error) {
	raw, exists := o[key]
	if !exists {
		return nil, nil
	}
	var value *string
	if json.Unmarshal(raw, &value) != nil || value == nil || strings.ContainsRune(*value, 0) {
		return nil, Invalid(key, "Expected a string")
	}
	return value, nil
}

// Int mirrors the scalar coercion in z.coerce.number().int() and bounds the
// result to the range accepted by the database column.
func (o Object) Int(key string, min, max int32) (*int32, error) {
	raw, exists := o[key]
	if !exists {
		return nil, nil
	}
	var value any
	bad := Invalid(key, "Expected an integer in the allowed range")
	if json.Unmarshal(raw, &value) != nil {
		return nil, bad
	}
	var n float64
	switch value := value.(type) {
	case float64:
		n = value
	case string:
		value = strings.TrimSpace(value)
		if value != "" {
			if strings.Contains(value, "_") {
				return nil, bad
			}
			if len(value) > 2 && value[0] == '0' && strings.ContainsRune("xXbBoO", rune(value[1])) {
				v, err := strconv.ParseUint(value, 0, 32)
				if err != nil {
					return nil, bad
				}
				n = float64(v)
			} else {
				v, err := strconv.ParseFloat(value, 64)
				if err != nil {
					return nil, bad
				}
				n = v
			}
		}
	case bool:
		if value {
			n = 1
		}
	case nil:
		// Number(null) is zero.
	default:
		return nil, bad
	}
	if n < float64(min) || n > float64(max) || math.Trunc(n) != n {
		return nil, bad
	}
	i := int32(n)
	return &i, nil
}

func (o Object) ID(key string) (*int64, error) {
	value, err := o.String(key)
	if err != nil || value == nil {
		return nil, err
	}
	id, err := httpx.ParseID(*value)
	if err != nil {
		return nil, Invalid(key, err.Error())
	}
	return &id, nil
}

// ParentID returns nil for omitted/empty, and a pointer to zero for explicit null.
func (o Object) ParentID(key string) (*int64, error) {
	var value *string
	raw, exists := o[key]
	if !exists {
		return nil, nil
	}
	if json.Unmarshal(raw, &value) != nil {
		return nil, Invalid(key, "Expected an ID or null")
	}
	if value == nil {
		return new(int64), nil
	}
	if *value == "" {
		return nil, nil
	}
	return o.ID(key)
}
