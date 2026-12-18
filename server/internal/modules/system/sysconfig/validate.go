package sysconfig

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"go-web/server/internal/shared/httpx"
)

func validateInput(input UpdateInput) error {
	var fields []httpx.FieldError
	for _, field := range []struct {
		name     string
		value    *string
		max      int
		required bool
	}{
		{"name", input.Name, 100, true},
		{"key", input.Key, 100, true},
		{"value", input.Value, 0, true},
		{"desc", input.Desc, 0, false},
	} {
		if field.value == nil {
			continue
		}
		value := *field.value
		switch {
		case !utf8.ValidString(value) || strings.ContainsRune(value, '\x00'):
			fields = append(fields, httpx.FieldError{Field: field.name, Message: "Invalid text"})
		case field.required && value == "":
			fields = append(fields, httpx.FieldError{Field: field.name, Message: "Required"})
		case field.max != 0 && httpx.Length(value) > field.max:
			fields = append(fields, httpx.FieldError{Field: field.name, Message: "Must have at most 100 characters"})
		}
	}
	if input.Type != nil {
		switch *input.Type {
		case "string", "number", "boolean", "json":
		default:
			fields = append(fields, httpx.FieldError{Field: "type", Message: "Must be string, number, boolean, or json"})
		}
	}
	if len(fields) == 0 {
		return nil
	}
	return &httpx.APIError{Code: http.StatusBadRequest, Message: "Validation failed", Errors: fields}
}
