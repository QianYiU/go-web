package menu

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go-web/server/internal/api"
	"go-web/server/internal/db"
	"go-web/server/internal/modules/iam/account"
	"go-web/server/internal/modules/iam/auth"
	"go-web/server/internal/modules/iam/role"
	"go-web/server/internal/platform/cache"
	"go-web/server/internal/platform/config"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/security"
	"go-web/server/internal/testutil"
)

type testIDs struct{ next atomic.Int64 }

func (i *testIDs) NextID() (int64, error) { return 9_007_199_254_740_992 + i.next.Add(1), nil }

type testLimiter struct{}

func (testLimiter) Allow(context.Context, string, string, int64, time.Duration, time.Duration) (cache.RateLimitResult, error) {
	return cache.RateLimitResult{}, nil
}

func TestMenuMoveRequiresAncestorGrantsPostgres(t *testing.T) {
	pool := testutil.NewPostgres(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	if _, err := pool.Exec(ctx, `
		INSERT INTO users(id,email,username,password_hash) VALUES
		(1,'owner@example.org','owner','hash'),(2,'reader@example.org','reader','hash');
		INSERT INTO auth_sessions(id,user_id,expires_at,expiration_mode) VALUES
		('00000000-0000-4000-8000-000000000001',1,now()+interval '1 day','fixed'),
		('00000000-0000-4000-8000-000000000002',2,now()+interval '1 day','fixed');
		INSERT INTO roles(id,name,code,system_key,status) VALUES
		(1,'owner','owner','super_admin',1),(2,'reader','reader',NULL,1),
		(3,'inactive','inactive',NULL,0),(4,'other','other',NULL,1);
		INSERT INTO user_roles(user_id,role_id) VALUES (1,1),(2,2),(2,4);
		INSERT INTO permissions(id,name,code) VALUES (1,'move','menu:update'),(2,'assign','role:assign-access');
		INSERT INTO role_permissions(role_id,permission_id) VALUES (1,1),(1,2);
		INSERT INTO menus(id,parent_id,name,code,type) VALUES
		(10,NULL,'A','a',0),(11,10,'C','c',1),(12,11,'D','d',2),
		(20,NULL,'Target root','target-root',0),(21,20,'B','b',1);
		INSERT INTO role_menus(role_id,menu_id) VALUES
		(2,10),(2,11),(2,12),(3,12),(3,21),(4,20),(4,21);
	`); err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{HTTP: config.HTTP{APIPrefix: "api"}}
	s, ids := store.New(pool), new(testIDs)
	writer := auditwrite.New(s, ids)
	policy := security.New(s, writer)
	accounts := account.New(s, ids, nil, writer)
	authn := auth.New(cfg, s, accounts, policy, nil, writer, ids, nil)
	router, err := api.NewRouter(cfg, api.Dependencies{
		CheckDatabase: pool.Ping, Limiter: testLimiter{}, Audit: writer,
		Authenticate: func(ctx context.Context, token string) (api.Actor, error) {
			id, _ := strconv.ParseInt(token, 10, 64)
			return policy.Current(ctx, id, "00000000-0000-4000-8000-00000000000"+token)
		},
	}, New(s, policy, ids).Register, role.New(s, policy, ids).Register, authn.Register)
	if err != nil {
		t.Fatal(err)
	}
	request := func(token, method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, method, "/api"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	want := func(res *httptest.ResponseRecorder, status int) any {
		t.Helper()
		var envelope struct {
			Data any
		}
		if res.Code != status || json.Unmarshal(res.Body.Bytes(), &envelope) != nil {
			t.Fatalf("expected %d, got %d %s", status, res.Code, res.Body.String())
		}
		return envelope.Data
	}
	const move = `{"parentId":"21","name":"Moved C"}`
	before := want(request("2", "GET", "/menu", ""), 200)
	conflict := request("1", "PUT", "/menu/11", move)
	want(conflict, 409)
	if !strings.Contains(conflict.Body.String(), "部分角色尚未获授目标父级菜单，请先调整角色授权后再移动") {
		t.Fatalf("unexpected menu conflict: %s", conflict.Body.String())
	}
	var original bool
	err = pool.QueryRow(ctx, `
		SELECT (SELECT parent_id=10 AND name='C' FROM menus WHERE id=11)
		AND (SELECT array_agg(menu_id ORDER BY menu_id)=ARRAY[10,11,12]::bigint[] FROM role_menus WHERE role_id=2)
	`).Scan(&original)
	if err != nil || !original || !reflect.DeepEqual(want(request("2", "GET", "/menu", ""), 200), before) {
		t.Fatalf("conflict changed tree or grants: %v, %v", original, err)
	}

	// Effective user grants came from two roles. The affected role needs the
	// ancestors itself, and adding B through role assignment also grants its root.
	want(request("1", "PUT", "/role/2/access", `{"menuIds":["12","21"]}`), 200)
	// A disabled, unassigned role holds only a descendant within the moved
	// subtree. B is insufficient since that role does not hold B's root.
	want(request("1", "PUT", "/menu/11", move), 409)
	want(request("1", "PUT", "/menu/11", `{"parentId":"10","caption":"same parent"}`), 200)
	want(request("1", "PUT", "/menu/11", `{"parentId":"","caption":"empty parent"}`), 200)
	want(request("1", "PUT", "/menu/11", `{"caption":"omitted parent"}`), 200)

	// Delay the last missing grant in another connection. A waiting move must
	// validate against the committed grant after acquiring the policy lock.
	holder, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Rollback(context.Background())
	if err := db.New(holder).SecurityLockPolicy(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := holder.Exec(ctx, "INSERT INTO role_menus(role_id,menu_id) VALUES (3,20)"); err != nil {
		t.Fatal(err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- request("1", "PUT", "/menu/11", move) }()
	for {
		var waiting bool
		err := holder.QueryRow(ctx, `SELECT EXISTS (
			SELECT FROM pg_locks WHERE locktype='advisory' AND NOT granted
			AND pg_backend_pid()=ANY(pg_blocking_pids(pid))
		)`).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		select {
		case res := <-done:
			t.Fatalf("menu move escaped the policy lock: %d %s", res.Code, res.Body.String())
		case <-time.After(5 * time.Millisecond):
		}
	}
	if err := holder.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	want(<-done, 200)
	tree := want(request("2", "GET", "/menu", ""), 200).([]any)
	me := want(request("2", "GET", "/auth/me?includeAccess=true", ""), 200).(map[string]any)
	if !reflect.DeepEqual(tree, me["menu"]) || len(tree) != 2 {
		t.Fatalf("inconsistent navigation: %v, %v", tree, me["menu"])
	}
	branch := tree[1].(map[string]any)["children"].([]any)[0].(map[string]any)
	child := branch["children"].([]any)[0].(map[string]any)
	if tree[1].(map[string]any)["id"] != "20" || branch["id"] != "21" || child["id"] != "11" ||
		child["name"] != "Moved C" || child["children"].([]any)[0].(map[string]any)["id"] != "12" {
		t.Fatalf("moved subtree is missing from navigation: %v", tree)
	}
	root := want(request("1", "PUT", "/menu/11", `{"parentId":null}`), 200).(map[string]any)
	if root["parentId"] != nil {
		t.Fatalf("explicit null failed to move the submenu to root: %v", root)
	}
}

func TestPostgresMenuHTTP(t *testing.T) {
	pool := testutil.NewPostgres(t)
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`
		INSERT INTO users (id,email,username,password_hash)
		VALUES (1,'admin@example.org','admin','hash'),(2,'editor@example.org','editor','hash'),(3,'reader@example.org','reader','hash');
		INSERT INTO auth_sessions (id,user_id,expires_at,expiration_mode)
		VALUES ('00000000-0000-4000-8000-000000000001',1,now()+interval '1 day','fixed'),
		       ('00000000-0000-4000-8000-000000000002',2,now()+interval '1 day','fixed'),
		       ('00000000-0000-4000-8000-000000000003',3,now()+interval '1 day','fixed');
		INSERT INTO roles (id,name,code) VALUES (1,'editor','editor'),(2,'reader','reader');
		INSERT INTO user_roles (user_id,role_id) VALUES (1,1),(2,1),(3,2);
		INSERT INTO permissions(id,name,code)
		SELECT n,code,code FROM unnest(ARRAY['menu:view','menu:create','menu:update','menu:delete']) WITH ORDINALITY AS p(code,n);
		INSERT INTO role_permissions (role_id,permission_id) SELECT 1,id FROM permissions;
	`)
	s := store.New(pool)
	ids := new(testIDs)
	audit := auditwrite.New(s, ids)
	policy := security.New(s, audit)
	actorID := map[string]int64{"1": 1, "2": 2, "3": 3}
	const sessionPrefix = "00000000-0000-4000-8000-00000000000"
	stale, err := policy.Current(ctx, 2, sessionPrefix+"2")
	if err != nil {
		t.Fatal(err)
	}
	auth := func(ctx context.Context, token string) (api.Actor, error) {
		if token == "stale" {
			return stale, nil
		}
		return policy.Current(ctx, actorID[token], sessionPrefix+token)
	}
	router, err := api.NewRouter(config.Config{HTTP: config.HTTP{APIPrefix: "api"}},
		api.Dependencies{CheckDatabase: pool.Ping, Authenticate: auth, Limiter: testLimiter{}, Audit: audit},
		New(s, policy, ids).Register,
	)
	if err != nil {
		t.Fatal(err)
	}
	request := func(token, method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api"+path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	do := func(token, method, path, body string, status int) any {
		t.Helper()
		res := request(token, method, path, body)
		var envelope struct {
			Success bool
			Data    any
		}
		if res.Code != status || json.Unmarshal(res.Body.Bytes(), &envelope) != nil || envelope.Success != (status < 400) {
			t.Fatalf("%s %s want %d got %d %s", method, path, status, res.Code, res.Body.String())
		}
		return envelope.Data
	}
	do("", http.MethodGet, "/menu", "", 401)
	if empty := do("3", http.MethodGet, "/menu", "", 200); !reflect.DeepEqual(empty, []any{}) {
		t.Fatalf("ungrouped user menu = %v", empty)
	}
	for _, denied := range []struct{ method, path string }{
		{"GET", "/menu/all"}, {"GET", "/menu/1"}, {"POST", "/menu"}, {"PUT", "/menu/1"}, {"DELETE", "/menu/1"},
	} {
		do("3", denied.method, denied.path, "{}", 403)
	}
	do("1", "POST", "/menu", `{"name":"Missing type","code":"missing-type"}`, 400)
	do("1", "POST", "/menu", `{"name":"Missing parent","code":"missing-parent","type":2,"parentId":"99"}`, 400)
	first := do("1", "POST", "/menu", `{"name":"First","code":"first","type":0}`, 201).(map[string]any)
	firstID := first["id"].(string)
	parsedID, err := strconv.ParseInt(firstID, 10, 64)
	if err != nil || parsedID <= 9_007_199_254_740_992 || first["parentId"] != nil || first["status"] != float64(1) {
		t.Fatalf("invalid new root: %v", first)
	}
	do("1", "POST", "/menu", `{"name":"Duplicate","code":"first","type":0}`, 409)
	leaf := do("1", "POST", "/menu",
		`{"name":"Leaf","code":"leaf","type":"2","parentId":"`+firstID+`","path":"/leaf","icon":"leaf","component":"/pages/leaf","redirect":"/next","hidden":true,"disabled":true,"keepAlive":true,"affix":true,"externalLink":"https://example.org/leaf","caption":"Leaf caption","ignored":"secret"}`,
		201).(map[string]any)
	leafID := leaf["id"].(string)
	exec("UPDATE menus SET info = 'tag', auth = 'one, two', \"desc\" = 'legacy' WHERE code = 'leaf'")
	got := do("1", "GET", "/menu/"+leafID, "", 200).(map[string]any)
	for key, want := range map[string]any{
		"parentId": firstID, "path": "/leaf", "icon": "leaf", "component": "/pages/leaf", "redirect": "/next",
		"externalLink": "https://example.org/leaf", "caption": "Leaf caption",
		"hidden": true, "disabled": true, "keepAlive": true, "affix": true, "info": "tag", "desc": "legacy", "auth": []any{"one", "two"},
	} {
		if !reflect.DeepEqual(got[key], want) {
			t.Fatalf("menu %s = %v, want %v", key, got[key], want)
		}
	}
	second := do("1", "POST", "/menu", `{"name":"Second","code":"second","type":0,"order":-2,"status":0}`, 201).(map[string]any)
	secondID := second["id"].(string)
	exec(`INSERT INTO role_menus (role_id,menu_id) SELECT 2,id FROM menus`)
	all := do("1", "GET", "/menu/all", "", 200).([]any)
	if len(all) != 2 || all[0].(map[string]any)["id"] != secondID || all[1].(map[string]any)["id"] != firstID {
		t.Fatalf("wrong management tree or sort order %v", all)
	}
	user := do("3", "GET", "/menu", "", 200).([]any)
	if len(user) != 1 || user[0].(map[string]any)["id"] != firstID ||
		user[0].(map[string]any)["children"].([]any)[0].(map[string]any)["id"] != leafID {
		t.Fatalf("wrong granted tree %v", user)
	}
	do("1", "PUT", "/menu/"+firstID, `{"parentId":"`+firstID+`"}`, 400)
	do("1", "PUT", "/menu/"+firstID, `{"parentId":"`+leafID+`"}`, 400)
	do("1", "DELETE", "/menu/"+firstID, "", 400)
	patched := do("1", "PUT", "/menu/"+leafID, `{"parentId":"","component":"","disabled":false,"order":0}`, 200).(map[string]any)
	if patched["parentId"] != firstID || patched["component"] != "/pages/leaf" || patched["disabled"] != false || patched["hidden"] != true {
		t.Fatalf("partial update overwrote fields: %v", patched)
	}
	patched = do("1", "PUT", "/menu/"+leafID, `{"parentId":null}`, 200).(map[string]any)
	if patched["parentId"] != nil {
		t.Fatalf("null did not clear parent: %v", patched)
	}
	if deleted := do("1", "DELETE", "/menu/"+leafID, "", 200); deleted != nil {
		t.Fatalf("delete data = %v, want null", deleted)
	}
	do("1", "GET", "/menu/"+leafID, "", 404)
	var links int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM role_menus WHERE menu_id::text = $1", leafID).Scan(&links); err != nil || links != 0 {
		t.Fatalf("role grant removal: %d, %v", links, err)
	}

	start, codes := make(chan struct{}), make(chan int, 2)
	move := func(token, target, parent string) {
		<-start
		codes <- request(token, "PUT", "/menu/"+target, `{"parentId":"`+parent+`"}`).Code
	}
	go move("1", firstID, secondID)
	go move("2", secondID, firstID)
	close(start)
	status := []int{<-codes, <-codes}
	slices.Sort(status)
	if !slices.Equal(status, []int{200, 400}) {
		t.Fatalf("opposing moves returned %v", status)
	}
	left := do("1", "GET", "/menu/"+firstID, "", 200).(map[string]any)
	right := do("1", "GET", "/menu/"+secondID, "", 200).(map[string]any)
	if !(left["parentId"] == secondID && right["parentId"] == nil || left["parentId"] == nil && right["parentId"] == firstID) {
		t.Fatalf("wrong committed parents %v and %v", left["parentId"], right["parentId"])
	}
	exec("UPDATE permissions SET status = 0 WHERE code = 'menu:update'")
	do("stale", "PUT", "/menu/"+firstID, `{"name":"Revoked edit"}`, 403)
	var success, failed, disclosed int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE status = 1 AND method = 'INTERNAL'),
		       count(*) FILTER (WHERE status = 0 AND method IN ('POST','PUT','DELETE')),
		       count(*) FILTER (WHERE params LIKE '%secret%' OR params LIKE '%Revoked edit%')
		FROM operation_logs WHERE module = 'menu' AND category = 'security'
	`).Scan(&success, &failed, &disclosed); err != nil || success != 7 || failed != 8 || disclosed != 0 {
		t.Fatalf("menu audit success=%d failed=%d disclosed=%d: %v", success, failed, disclosed, err)
	}
	exec("ALTER TABLE operation_logs ADD CHECK (module <> 'menu') NOT VALID")
	do("1", "POST", "/menu", `{"name":"Rolled back","code":"rolled-back","type":0}`, 500)
	var saved bool
	if err := pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM menus WHERE code = 'rolled-back')").Scan(&saved); err != nil || saved {
		t.Fatalf("mutation persisted with a failed security audit: saved=%v, %v", saved, err)
	}
}
