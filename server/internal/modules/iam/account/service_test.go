package account

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/shared/password"
)

func wantStatus(t *testing.T, err error, code int) {
	t.Helper()
	var apiErr *httpx.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != code {
		t.Fatalf("expected %d, got %v", code, err)
	}
}

func TestRegistrationValidation(t *testing.T) {
	for _, input := range []Registration{
		{"invalid", "person", "PasswordCase93"},
		{"a@example.org", "ab", "PasswordCase93"},
		{"a@example.org", "person", "password123"},
	} {
		_, err := new(Service).Register(t.Context(), input)
		wantStatus(t, err, 400)
	}
	wantStatus(t, registrationAllowed(false, pgx.ErrNoRows), 403)
	wantStatus(t, registrationAllowed(false, errors.New("private")), 503)
	wantStatus(t, passwordError(password.ErrBusy), 503)
}
