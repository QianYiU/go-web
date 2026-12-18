package sysconfig

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"go-web/server/internal/db"
	"go-web/server/internal/shared/httpx"
)

func ptr(s string) *string { return &s }

func requireStatus(t *testing.T, err error, want int) {
	t.Helper()
	var apiErr *httpx.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != want {
		t.Fatalf("error = %v, want HTTP %d", err, want)
	}
}

func TestInputValidationAndOptionalFields(t *testing.T) {
	if err := validateInput(UpdateInput{Name: ptr(strings.Repeat("界", 100)), Key: ptr(strings.Repeat("🙂", 50))}); err != nil {
		t.Fatal(err)
	}
	for _, input := range []UpdateInput{
		{Name: ptr(strings.Repeat("🙂", 51))}, {Key: ptr("")}, {Value: ptr("")}, {Type: ptr("")}, {Desc: ptr("\x00")},
	} {
		requireStatus(t, validateInput(input), http.StatusBadRequest)
	}
	current := db.SysConfig{Key: RegisterEnabledKey, Type: "boolean", Value: "true", IsBuiltIn: true}
	updated, fields, err := applyUpdate(current, UpdateInput{Value: ptr("false")})
	if err != nil || updated.Value != "false" || updated.Type != "boolean" || !slices.Equal(fields, []string{"value"}) {
		t.Fatalf("partial update = %+v, fields = %v, err = %v", updated, fields, err)
	}
}
