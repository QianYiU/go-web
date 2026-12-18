package dictionary

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"go-web/server/internal/db"
	"go-web/server/internal/shared/httpx"
)

func ptr[T any](value T) *T { return &value }

func checkStatus(t *testing.T, err error, want int) {
	t.Helper()
	var apiErr *httpx.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != want {
		t.Fatalf("error = %v, want HTTP %d", err, want)
	}
}

func TestDictionaryValidationAndResponse(t *testing.T) {
	if err := (TypeInput{Name: ptr(strings.Repeat("🙂", 50)), Code: ptr("code")}).validate(true); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []TypeInput{{Code: ptr("")}, {Name: ptr(strings.Repeat("🙂", 51))}, {Status: ptr(int32(2))}} {
		checkStatus(t, bad.validate(false), http.StatusBadRequest)
	}
	checkStatus(t, (ItemInput{Label: ptr("Label"), Value: ptr("Value")}).validate(true), http.StatusBadRequest)
	row := typeResponse(db.DictType{ID: 9_007_199_254_740_993, Code: "code"})
	data, err := json.Marshal(row)
	if err != nil || strings.Contains(string(data), `"items"`) || !strings.Contains(string(data), `"id":"9007199254740993"`) {
		t.Fatalf("type JSON = %s, %v", data, err)
	}
	children := listResponse([]db.DictItem(nil), itemResponse)
	row.Items = &children
	data, err = json.Marshal(row)
	if err != nil || !strings.Contains(string(data), `"items":[]`) {
		t.Fatalf("type with items JSON = %s, %v", data, err)
	}
}
