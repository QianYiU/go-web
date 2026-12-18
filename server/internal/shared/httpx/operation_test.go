package httpx

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestOperationErrorName(t *testing.T) {
	postgres := &pgconn.PgError{Code: "23505", Message: "private SQL detail"}
	for _, tc := range []struct {
		name      string
		err       error
		immediate bool
		want      string
	}{
		{"direct validation", &APIError{Code: http.StatusBadRequest}, true, "BadRequestException"},
		{"deferred validation", &APIError{Code: http.StatusBadRequest, Errors: []FieldError{{Field: "name"}}}, false, "BadRequestException"},
		{"business rule", &APIError{Code: http.StatusBadRequest}, false, "BusinessException"},
		{"authorization", &APIError{Code: http.StatusForbidden}, false, "ForbiddenException"},
		{"missing", &APIError{Code: http.StatusNotFound}, false, "NotFoundException"},
		{"conflict", fmt.Errorf("position: %w", &APIError{Code: http.StatusConflict}), false, "ConflictException"},
		{"database", postgres, false, "Error"},
		{"translated database error", &APIError{Code: http.StatusConflict, Cause: postgres}, false, "Error"},
		{"internal", errors.New("private internal detail"), false, "Error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/position", nil)
			meta := TrackOperation(c, true)
			if tc.immediate {
				e, ok := tc.err.(*APIError)
				if !ok {
					t.Fatal("immediate error must be an API error")
				}
				Error(c, e)
			} else {
				Fail(c, tc.err)
			}
			if got := meta.ErrorName(c); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
