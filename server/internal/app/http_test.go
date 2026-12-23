package app_test

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"go-web/server/internal/modules/system/sysconfig"
)

type contractRoute struct {
	access string
	status int
	hit    bool
}

type liveAPI struct {
	t              *testing.T
	client         http.Client
	base, token    string
	idempotencyKey string
	cookie         *http.Cookie
	routes         map[string]*contractRoute
}

func (a *liveAPI) call(key, param, body string, want int) any {
	a.t.Helper()
	return a.request(key, param, body, "application/json", want)
}

func (a *liveAPI) request(key, param, body, contentType string, want int) any {
	a.t.Helper()
	method, path, _ := strings.Cut(key, " ")
	pattern, _, _ := strings.Cut(path, "?")
	route := a.routes[method+" "+pattern]
	if route == nil {
		a.t.Fatalf("unknown route: %s", key)
	}
	if want == 0 {
		want = route.status
	}
	path = strings.NewReplacer(":id", param, ":typeId", param, ":key", param, ":code", param, ":sessionId", param, ":fileName", param).Replace(path)
	req, err := http.NewRequestWithContext(a.t.Context(), method, a.base+path, strings.NewReader(body))
	if err != nil {
		a.t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if a.idempotencyKey != "" && pattern == "/scheduled-task/:id/run" {
		req.Header.Set("Idempotency-Key", a.idempotencyKey)
	}
	if a.token != "" {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	if a.cookie != nil && (path == "/auth/refresh" || path == "/auth/logout") {
		req.AddCookie(a.cookie)
	}
	res, err := a.client.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer res.Body.Close()
	var envelope struct {
		Success                           bool
		Status                            int
		TraceID, Timestamp, Message, Path string
		Data                              any
	}
	if err := json.NewDecoder(res.Body).Decode(&envelope); err != nil || envelope.TraceID == "" || envelope.TraceID != res.Header.Get("X-Trace-Id") || envelope.Timestamp == "" || res.StatusCode != want || envelope.Success != (want < 400) || (envelope.Status == 0) != envelope.Success {
		a.t.Fatalf("%s: got HTTP %d, expected %d with valid envelope (%v)", key, res.StatusCode, want, err)
	}
	if _, err := time.Parse("2006-01-02T15:04:05.000Z", envelope.Timestamp); err != nil {
		a.t.Fatalf("%s: invalid UTC timestamp: %v", key, err)
	}
	if envelope.Success && envelope.Message != "Success" || !envelope.Success && (envelope.Status != -1 || envelope.Message == "" || envelope.Path != req.URL.Path) {
		a.t.Fatalf("%s: invalid message, status or error path %q", key, envelope.Path)
	}
	if want == 429 && res.Header.Get("Retry-After") == "" {
		a.t.Fatal("missing Retry-After")
	}
	if res.StatusCode == route.status {
		route.hit = true
	}
	cookies := res.Cookies()
	clearCookie := envelope.Success && (path == "/auth/logout" || path == "/auth/password") || path == "/auth/refresh" && want == 401
	setCookie := envelope.Success && (path == "/auth/login" || path == "/auth/refresh")
	if setCookie || clearCookie {
		if len(cookies) != 1 || cookies[0].Name != "refreshToken" || cookies[0].Path != "/api/auth" || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode || !cookies[0].Secure {
			a.t.Fatalf("invalid production cookie for %s", key)
		}
		if clearCookie {
			if cookies[0].Value != "" || cookies[0].MaxAge >= 0 {
				a.t.Fatal("cookie not cleared")
			}
			a.cookie = nil
		} else {
			result, ok := envelope.Data.(map[string]any)
			token, _ := result["accessToken"].(string)
			if !ok || len(result) != 1 || token == "" || cookies[0].Value == "" || cookies[0].Expires.IsZero() || a.cookie != nil && a.cookie.Value == cookies[0].Value {
				a.t.Fatalf("invalid or reused credentials for %s", key)
			}
			a.token, a.cookie = token, cookies[0]
		}
	} else if len(cookies) != 0 {
		a.t.Fatalf("unexpected Set-Cookie for %s", key)
	}
	return envelope.Data
}

func (a *liveAPI) ok(key, param, body string) any {
	a.t.Helper()
	return a.call(key, param, body, 0)
}

func (a *liveAPI) deny(anonymous bool) {
	a.t.Helper()
	for key, route := range a.routes {
		if route.access == "public" {
			continue
		}
		if anonymous {
			a.call(key, "1", "", 401)
		} else if route.access != "bearer" {
			a.call(key, "1", "", 403)
		}
	}
}

// Removing just the documented permission catches accidental substitutions
// that an all-permissions administrator and an unprivileged user would miss.
func (a *liveAPI) checkPermissionCodes(pool *pgxpool.Pool) {
	a.t.Helper()
	byCode := make(map[string][]string)
	for key, route := range a.routes {
		if route.access != "public" && route.access != "bearer" {
			byCode[route.access] = append(byCode[route.access], key)
		}
	}
	setStatus := func(code string, status int) {
		a.t.Helper()
		tag, err := pool.Exec(a.t.Context(), "UPDATE permissions SET status=$2 WHERE code=$1 AND status<>$2", code, status)
		if err != nil || tag.RowsAffected() != 1 {
			a.t.Fatalf("change permission %q: %v", code, err)
		}
	}
	count := 0
	for code, routes := range byCode {
		setStatus(code, 0)
		for _, key := range routes {
			a.call(key, "1", "", http.StatusForbidden)
			count++
		}
		setStatus(code, 1)
	}
	a.t.Logf("verified individual revocation of %d permission codes on %d routes", len(byCode), count)
}

func jsonBody(values map[string]string) string {
	data, _ := json.Marshal(values)
	return string(data)
}

func exerciseHTTP(t *testing.T, base, secret string, pool *pgxpool.Pool, codes <-chan string) {
	f, err := os.Open("../../test/contract/routes.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	a := &liveAPI{t: t, base: base + "/api", client: http.Client{Timeout: 15 * time.Second}, routes: map[string]*contractRoute{}}
	defer a.client.CloseIdleConnections()
	for _, row := range rows[1:] {
		status, err := strconv.Atoi(row[5])
		if err != nil {
			t.Fatal(err)
		}
		a.routes[row[1]+" "+strings.TrimPrefix(row[2], "/api")] = &contractRoute{access: row[3], status: status}
	}
	if len(a.routes) != 101 {
		t.Fatal("route contract changed")
	}
	for _, path := range []string{"/health", "/health/readiness", "/health/liveness", "/health/snowflake"} {
		a.ok("GET "+path, "", "")
	}
	// Guards run after the route limiter. The two public probes stay available
	// when the protected root has exhausted its own bucket.
	a.deny(true)
	a.call("POST /auth/login", "", `{"username":"provisioned","password":"failed-attempt-marker"}`, 401)
	a.ok("POST /auth/login", "", jsonBody(map[string]string{"email": " Admin@Example.ORG ", "password": secret}))
	if a.ok("GET ", "", "") != "Hello World!" {
		t.Fatal("invalid home")
	}
	if profile := a.ok("GET /auth/me", "", "").(map[string]any); profile["username"] != "provisioned" || profile["permissions"] != nil || profile["passwordHash"] != nil {
		t.Fatal("invalid basic profile")
	}
	full := a.ok("GET /auth/me?includeAccess=true", "", "").(map[string]any)
	if len(full["permissions"].([]any)) != 54 || len(full["menu"].([]any)) != 2 || len(full["roles"].([]any)) != 1 {
		t.Fatal("missing seed access")
	}
	a.ok("PUT /auth/me", "", `{"nickname":"Provisioned"}`)
	a.call("PUT /auth/me", "", `{"roles":[]}`, 400)
	a.ok("POST /auth/refresh", "", "")
	a.management()
	a.encodedLookups()
	a.logs(pool, secret)
	a.usersAndSessions(pool)
	a.menusAndNotices(pool)
	a.files()
	a.scheduler(pool)
	a.checkPermissionCodes(pool)
	a.registration()
	a.resetByEmail(codes)
	a.ok("POST /auth/logout", "", "")
	a.call("GET /auth/me", "", "", 401)
	// Two previous home requests (one anonymous, one signed) share a bucket.
	a.token = ""
	for range 98 {
		a.call("GET ", "", "", 401)
	}
	a.call("GET ", "", "", 429)
	a.ok("GET /health/liveness", "", "")
	a.ok("GET /health/readiness", "", "")
	for key, route := range a.routes {
		if !route.hit {
			t.Errorf("no successful request for %s", key)
		}
	}
	t.Logf("exercised all %d routes via API binary", len(a.routes))
}

func (a *liveAPI) registration() {
	admin, cookie := a.token, a.cookie
	member := jsonBody(map[string]string{"username": "member", "email": "member@example.org", "password": "Member9-Test"})
	a.call("POST /auth/register", "", member, 403)
	id := a.ok("GET /sys-config/key/:key", sysconfig.RegisterEnabledKey, "").(map[string]any)["id"].(string)
	a.ok("PUT /sys-config/:id", id, `{"value":"true"}`)
	a.token, a.cookie = "", nil
	a.ok("POST /auth/register", "", member)
	a.ok("POST /auth/signup", "", strings.ReplaceAll(member, "member", "another"))
	a.ok("POST /auth/login", "", member)
	a.deny(false)
	a.ok("PUT /auth/password", "", `{"oldPassword":"Member9-Test","password":"Changed9-Test"}`)
	a.call("GET /auth/me", "", "", 401)
	a.token, a.cookie = admin, cookie
	a.ok("PUT /sys-config/:id", id, `{"value":"false"}`)
}

func (a *liveAPI) management() {
	for _, domain := range []string{"permission", "role", "department", "position", "sys-config", "dictionary/type"} {
		path := "/" + domain
		create := jsonBody(map[string]string{"code": "batch3", "name": "Batch 3"})
		if domain == "sys-config" {
			create = `{"name":"Batch 3","key":"test.batch3","value":"test","type":"string"}`
		}
		row := a.ok("POST "+path, "", create).(map[string]any)
		id := row["id"].(string)
		a.ok("GET "+path, "", "")
		a.ok("GET "+path+"/:id", id, "")
		a.ok("PUT "+path+"/:id", id, `{"name":"Updated"}`)
		switch domain {
		case "position":
			a.call("POST /position", "", create, http.StatusConflict)
		case "department":
			a.ok("GET /department/list", "", "")
		case "role":
			a.ok("GET /role/:id/access", id, "")
			a.ok("PUT /role/:id/access", id, `{"menuIds":[],"permissionIds":[]}`)
		case "dictionary/type":
			item := a.ok("POST /dictionary/item", "", jsonBody(map[string]string{"dictTypeId": id, "value": "v", "label": "One"})).(map[string]any)["id"].(string)
			a.ok("PUT /dictionary/item/:id", item, `{"label":"Two"}`)
			a.ok("GET /dictionary/item/type/:typeId", id, "")
			dict := a.ok("GET /dictionary/code/:code", "batch3", "").(map[string]any)
			if len(dict["items"].([]any)) != 1 {
				a.t.Fatal("missing dictionary items")
			}
			a.ok("DELETE /dictionary/item/:id", item, "")
		}
		a.ok("DELETE "+path+"/:id", id, "")
	}
}

func (a *liveAPI) encodedLookups() {
	a.t.Helper()
	for _, tc := range []struct{ create, lookup, body string }{
		{"/sys-config", "/sys-config/key/:key", `{"name":"Slash","key":"a/b","value":"test","type":"string"}`},
		{"/dictionary/type", "/dictionary/code/:code", `{"name":"Slash","code":"a/b"}`},
	} {
		row := a.ok("POST "+tc.create, "", tc.body).(map[string]any)
		id := row["id"].(string)
		found := a.ok("GET "+tc.lookup, "a%2Fb", "").(map[string]any)
		if found["id"] != id {
			a.t.Fatalf("encoded lookup returned another record: %s", tc.lookup)
		}
		a.ok("DELETE "+tc.create+"/:id", id, "")
	}
}

func (a *liveAPI) logs(pool *pgxpool.Pool, secret string) {
	t := a.t
	ctx := t.Context()
	var valid bool
	var data []byte
	err := pool.QueryRow(ctx, `SELECT
 count(*) FILTER(WHERE module='auth' AND action='login' AND status=1)=1
 AND count(*) FILTER(WHERE module='auth' AND action='login' AND status=0)=1
 AND count(*) FILTER(WHERE category='operation' AND module='position' AND action='create' AND result::jsonb->>'id' IS NOT NULL AND params::jsonb->'bodyKeys' ? 'name')=1
 AND count(*) FILTER(WHERE module='position' AND action='create' AND status=0 AND error_msg='ConflictException' AND result IS NULL)=1
 AND count(*) FILTER(WHERE module='position' AND action='delete' AND status=1 AND result IS NULL)=1
 AND count(*) FILTER(WHERE category='security' AND module='role' AND action='create')=1
 AND (SELECT count(*) FROM login_logs)=2,
 json_agg(operation_logs) FROM operation_logs`).Scan(&valid, &data)
	if err != nil || !valid {
		t.Fatalf("unexpected audit counts: %v", err)
	}
	for _, s := range []string{secret, "failed-attempt-marker", a.token, a.cookie.Value} {
		if bytes.Contains(data, []byte(s)) {
			t.Fatal("audit stored a credential")
		}
	}
	_, err = pool.Exec(ctx, `INSERT INTO login_logs(id,username,status,created_at) SELECT i,'old',1,now()-interval '181 days' FROM generate_series(1,2) i;
 INSERT INTO operation_logs(id,module,action,method,url,status,category,created_at)
 SELECT i,'old','old','POST','/',1,CASE WHEN i=3 THEN 'security' ELSE 'operation' END,now()-interval '181 days' FROM generate_series(1,3) i`)
	if err != nil {
		t.Fatal(err)
	}
	a.call("DELETE /operation-log/:id", "3", "", 403)
	for _, path := range []string{"/login-log", "/operation-log"} {
		a.ok("GET "+path+"?page=1&pageSize=10", "", "")
		a.ok("DELETE "+path+"/:id", "1", "")
		result := a.ok("DELETE "+path+"/clean", "", "").(map[string]any)
		if result["deletedCount"] != float64(1) || result["hasMore"] != false {
			t.Fatal("cleanup count or pagination")
		}
	}
	a.call("DELETE /operation-log/:id", "3", "", 403)
}
