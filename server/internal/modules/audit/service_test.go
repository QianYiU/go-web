package audit

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"testing"
	"time"

	"go-web/server/internal/shared/httpx"
)

func checkStatus(t *testing.T, err error, want int) {
	t.Helper()
	var apiErr *httpx.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != want {
		t.Fatalf("error = %v, want HTTP %d", err, want)
	}
}

func TestPaginationAndCleanupCancellation(t *testing.T) {
	page, err := bindPage(url.Values{"page": {"2e0"}, "pageSize": {"10"}, "keyword": {"user"}})
	if err != nil || page.Page != 2 || page.PageSize != 10 || page.Keyword != "user" {
		t.Fatalf("page = %+v, %v", page, err)
	}
	for _, values := range []url.Values{{"page": {"0"}}, {"pageSize": {"101"}}, {"page": {"1", "2"}}, {"order": {"unknown"}}} {
		_, err := bindPage(values)
		checkStatus(t, err, http.StatusBadRequest)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := &Service{now: time.Now}
	count := 0
	result, err := runKind(ctx, ctx, CleanupOptions{RetentionDays: MinRetentionDays, MaxBatches: 10, Execute: true}, s.cutoff(MinRetentionDays), func(context.Context) (KindCleanupResult, error) {
		count++
		cancel()
		return KindCleanupResult{DeletedCount: 1, HasMore: true}, nil
	})
	if !errors.Is(err, context.Canceled) || count != 1 || result.DeletedCount != 1 || !result.HasMore {
		t.Fatalf("cleanup after cancellation = %+v, count = %d, err = %v", result, count, err)
	}
}
