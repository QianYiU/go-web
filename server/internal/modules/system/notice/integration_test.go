package notice

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go-web/server/internal/api"
	"go-web/server/internal/platform/cache"
	"go-web/server/internal/platform/config"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/testutil"
)

type testIDs int64

func (ids *testIDs) NextID() (int64, error) {
	*ids++
	return int64(*ids), nil
}

type testLimiter struct{}

func (testLimiter) Allow(context.Context, string, string, int64, time.Duration, time.Duration) (cache.RateLimitResult, error) {
	return cache.RateLimitResult{}, nil
}

func TestPostgresNoticeHTTP(t *testing.T) {
	pool := testutil.NewPostgres(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `INSERT INTO users (id,email,username,password_hash)
		VALUES (9007199254740993,'author@example.org','author','hash')`); err != nil {
		t.Fatal(err)
	}
	ids := testIDs(9_007_199_254_740_993)
	s := store.New(pool)
	auth := func(_ context.Context, token string) (api.Actor, error) {
		actor := api.Actor{ID: 9_007_199_254_740_993, SessionID: "test-session", Username: "author"}
		if token == "author" {
			actor.Permissions = []string{"notice:view", "notice:create", "notice:update", "notice:delete"}
		}
		return actor, nil
	}
	router, err := api.NewRouter(config.Config{HTTP: config.HTTP{APIPrefix: "api"}},
		api.Dependencies{CheckDatabase: pool.Ping, Authenticate: auth, Limiter: testLimiter{}, Audit: auditwrite.New(s, &ids)},
		New(s, &ids).Register,
	)
	if err != nil {
		t.Fatal(err)
	}
	do := func(token, method, path, body string, status int) any {
		t.Helper()
		req := httptest.NewRequest(method, "/api"+path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		var envelope struct {
			Success bool
			Data    any
		}
		if res.Code != status || json.Unmarshal(res.Body.Bytes(), &envelope) != nil || envelope.Success != (status < 400) {
			t.Fatalf("%s %s want %d got %d %s", method, path, status, res.Code, res.Body.String())
		}
		return envelope.Data
	}
	do("", http.MethodGet, "/notice", "", 401)
	for _, denied := range []struct{ method, path string }{
		{"GET", "/notice"}, {"GET", "/notice/1"}, {"POST", "/notice"}, {"PUT", "/notice/1"}, {"DELETE", "/notice/1"},
	} {
		do("reader", denied.method, denied.path, "{}", 403)
	}
	for _, invalid := range []string{
		`{"content":"body"}`, `{"title":"","content":"body"}`, `{"title":"x","content":""}`, `{"title":"x","content":null}`,
		`{"title":"` + strings.Repeat("🌲", 101) + `","content":"body"}`, `{"title":"x","content":"body","type":3}`,
		`{"title":"x","content":"body","status":-1}`,
	} {
		do("author", "POST", "/notice", invalid, 400)
	}
	for _, query := range []string{"page=0", "page=1.5", "page=1&page=2", "pageSize=101", "pageSize=", "order=invalid", "keyword=%00"} {
		do("author", "GET", "/notice?"+query, "", 400)
	}
	empty := do("author", "GET", "/notice", "", 200).(map[string]any)
	if empty["total"] != float64(0) || empty["totalPages"] != float64(0) ||
		empty["page"] != float64(1) || empty["pageSize"] != float64(10) || len(empty["list"].([]any)) != 0 {
		t.Fatalf("empty notice page = %v", empty)
	}

	const payload = "private-notice-payload"
	first := do("author", "POST", "/notice", `{"title":"Alpha private","content":"`+payload+`","createdBy":"1"}`, 201).(map[string]any)
	firstID := first["id"].(string)
	if first["createdBy"] != "9007199254740993" || first["type"] != float64(1) || first["status"] != float64(1) || first["content"] != payload {
		t.Fatalf("invalid creation or creator: %v", first)
	}
	second := do("author", "POST", "/notice", `{"title":"Alpha alert","content":"alert","type":"2","status":"0"}`, 201).(map[string]any)
	secondID := second["id"].(string)
	if second["type"] != float64(2) || second["status"] != float64(0) {
		t.Fatalf("notice did not preserve requested type/status: %v", second)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO notices (id,title,content) VALUES (1,'Other','Alpha only in content');
		UPDATE notices SET created_at = '2026-12-18T00:00:00.123Z' WHERE title LIKE 'Alpha%';
	`)
	if err != nil {
		t.Fatal(err)
	}
	for i, tc := range []struct{ query, id string }{{"1&order=asc&orderBy=title", secondID}, {"2", firstID}, {"3", ""}} {
		page := do("author", "GET", "/notice?keyword=Alpha&pageSize=1&page="+tc.query, "", 200).(map[string]any)
		items := page["list"].([]any)
		if page["total"] != float64(2) || page["totalPages"] != float64(2) || page["page"] != float64(i+1) ||
			page["pageSize"] != float64(1) || tc.id == "" && len(items) != 0 ||
			tc.id != "" && (len(items) != 1 || items[0].(map[string]any)["id"] != tc.id ||
				items[0].(map[string]any)["createdAt"] != "2026-12-18T00:00:00.123Z") {
			t.Fatalf("invalid filtered page %v", page)
		}
	}
	if legacy := do("author", "GET", "/notice/0001", "", 200).(map[string]any); legacy["id"] != "1" || legacy["createdBy"] != nil {
		t.Fatalf("legacy notice with no creator = %v", legacy)
	}
	if detail := do("author", "GET", "/notice/"+firstID, "", 200).(map[string]any); detail["content"] != payload {
		t.Fatalf("wrong notice detail: %v", detail)
	}
	do("author", "PUT", "/notice/"+firstID, `{"title":""}`, 400)
	updated := do("author", "PUT", "/notice/"+firstID, `{"title":"Renamed","status":0,"createdBy":"1"}`, 200).(map[string]any)
	if updated["title"] != "Renamed" || updated["content"] != payload || updated["createdBy"] != first["createdBy"] ||
		updated["status"] != float64(0) || updated["type"] != float64(1) {
		t.Fatalf("partial update changed omitted fields: %v", updated)
	}
	if deleted := do("author", "DELETE", "/notice/"+firstID, "", 200); deleted != nil {
		t.Fatalf("delete returned %v", deleted)
	}
	do("author", "GET", "/notice/"+firstID, "", 404)
	do("author", "PUT", "/notice/"+firstID, "{}", 404)
	do("author", "DELETE", "/notice/"+firstID, "", 404)
	var success, failed, foundResult, disclosed int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE status = 1),
		       count(*) FILTER (WHERE status = 0),
		       count(*) FILTER (WHERE status = 1 AND result::jsonb->>'id' = $1),
		       count(*) FILTER (WHERE coalesce(params, '') || coalesce(result, '') LIKE '%' || $2 || '%')
		FROM operation_logs WHERE module = 'notice' AND category = 'operation'
	`, firstID, payload).Scan(&success, &failed, &foundResult, &disclosed); err != nil ||
		success != 4 || failed != 10 || foundResult != 2 || disclosed != 0 {
		t.Fatalf("notice audit success=%d failed=%d results=%d disclosed=%d: %v", success, failed, foundResult, disclosed, err)
	}
}
