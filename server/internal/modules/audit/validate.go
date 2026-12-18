package audit

import (
	"net/http"
	"strings"

	"go-web/server/internal/shared/httpx"
)

func (query PageQuery) validate() error {
	if query.Page < 1 || query.Page > maxPage {
		return validation("page", "Invalid page number")
	}
	if query.PageSize < 1 || query.PageSize > 100 {
		return validation("pageSize", "Must be between 1 and 100")
	}
	if strings.ContainsRune(query.Keyword, '\x00') {
		return validation("keyword", "Invalid text")
	}
	return nil
}

func validation(field, message string) *httpx.APIError {
	return &httpx.APIError{Code: http.StatusBadRequest, Message: "Validation failed", Errors: []httpx.FieldError{{Field: field, Message: message}}}
}
