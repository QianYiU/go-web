package dictionary

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"go-web/server/internal/shared/httpx"
)

type textField struct {
	name     string
	value    *string
	max      int
	required bool
}

func (i TypeInput) validate(create bool) error {
	return validate(i.Status, []textField{{"name", i.Name, 100, create}, {"code", i.Code, 100, create}, {"desc", i.Desc, 0, false}})
}

func (i ItemInput) validate(create bool) error {
	if (create && i.DictTypeID == nil) || (i.DictTypeID != nil && *i.DictTypeID <= 0) {
		return invalid([]httpx.FieldError{{Field: "dictTypeId", Message: "Invalid dictionary type ID"}})
	}
	return validate(i.Status, []textField{
		{"label", i.Label, 100, create}, {"value", i.Value, 100, create}, {"cssClass", i.CSSClass, 100, false},
		{"tagType", i.TagType, 50, false}, {"desc", i.Desc, 0, false},
	})
}

func validate(status *int32, fields []textField) error {
	var errs []httpx.FieldError
	for _, field := range fields {
		value := valueOr(field.value, "")
		switch {
		case value == "" && (field.required || (field.value != nil && isRequiredText(field.name))):
			errs = append(errs, httpx.FieldError{Field: field.name, Message: "Required"})
		case !utf8.ValidString(value) || strings.ContainsRune(value, '\x00'):
			errs = append(errs, httpx.FieldError{Field: field.name, Message: "Invalid text"})
		case field.max != 0 && httpx.Length(value) > field.max:
			errs = append(errs, httpx.FieldError{Field: field.name, Message: "Text is too long"})
		}
	}
	if status != nil && *status != 0 && *status != 1 {
		errs = append(errs, httpx.FieldError{Field: "status", Message: "Must be 0 or 1"})
	}
	if len(errs) != 0 {
		return invalid(errs)
	}
	return nil
}

func isRequiredText(name string) bool {
	return name == "name" || name == "code" || name == "label" || name == "value"
}

func invalid(fields []httpx.FieldError) error {
	return &httpx.APIError{Code: http.StatusBadRequest, Message: "Validation failed", Errors: fields}
}
