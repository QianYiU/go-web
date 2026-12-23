package app_test

import (
	"reflect"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

func (a *liveAPI) menusAndNotices(pool *pgxpool.Pool) {
	a.t.Helper()
	profile := a.ok("GET /auth/me?includeAccess=true", "", "").(map[string]any)
	userMenus := a.ok("GET /menu", "", "").([]any)
	if len(userMenus) == 0 || !reflect.DeepEqual(userMenus, profile["menu"]) {
		a.t.Fatal("current-user menu tree differs from profile")
	}
	menu := a.ok("POST /menu", "", `{
		"name":"Batch 4 route","code":"batch4:menu","type":2,"path":"/batch4",
		"component":"/pages/batch4","hidden":true,"keepAlive":true
	}`).(map[string]any)
	menuID := menu["id"].(string)
	found := false
	for _, entry := range a.ok("GET /menu/all", "", "").([]any) {
		found = found || entry.(map[string]any)["id"] == menuID
	}
	if !found {
		a.t.Fatal("created menu absent from management tree")
	}
	menu = a.ok("GET /menu/:id", menuID, "").(map[string]any)
	if menu["component"] != "/pages/batch4" || menu["hidden"] != true || menu["keepAlive"] != true {
		a.t.Fatalf("menu flags and path did not round trip: %v", menu)
	}
	menu = a.ok("PUT /menu/:id", menuID, `{"disabled":true}`).(map[string]any)
	if menu["disabled"] != true || menu["hidden"] != true {
		a.t.Fatalf("menu patch did not preserve omitted flags: %v", menu)
	}
	a.call("PUT /menu/:id", menuID, jsonBody(map[string]string{"parentId": menuID}), 400)
	if a.ok("DELETE /menu/:id", menuID, "") != nil {
		a.t.Fatal("menu deletion must return null")
	}

	const privateContent = "batch-four-notice-content"
	notice := a.ok("POST /notice", "", `{"title":"Batch 4 notice","content":"`+privateContent+`","createdBy":"1"}`).(map[string]any)
	noticeID := notice["id"].(string)
	if notice["createdBy"] != profile["id"] || notice["status"] != float64(1) || notice["type"] != float64(1) {
		a.t.Fatalf("invalid notice creator or defaults: %v", notice)
	}
	page := a.ok("GET /notice?keyword=Batch%204%20notice&pageSize=1", "", "").(map[string]any)
	items := page["list"].([]any)
	if page["total"] != float64(1) || page["totalPages"] != float64(1) || len(items) != 1 || items[0].(map[string]any)["id"] != noticeID {
		a.t.Fatalf("invalid filtered notice page: %v", page)
	}
	if detail := a.ok("GET /notice/:id", noticeID, "").(map[string]any); detail["content"] != privateContent {
		a.t.Fatal("notice detail lost its content")
	}
	notice = a.ok("PUT /notice/:id", noticeID, `{"status":0}`).(map[string]any)
	if notice["status"] != float64(0) || notice["createdBy"] != profile["id"] || notice["content"] != privateContent {
		a.t.Fatalf("invalid notice patch: %v", notice)
	}
	if a.ok("DELETE /notice/:id", noticeID, "") != nil {
		a.t.Fatal("notice deletion must return null")
	}
	a.call("GET /notice/:id", noticeID, "", 404)
	a.call("DELETE /notice/:id", noticeID, "", 404)

	var menuSuccess, menuFailure, noticeSuccess, noticeFailure int
	var noticeResult, payload string
	err := pool.QueryRow(a.t.Context(), `
		SELECT
			count(*) FILTER (WHERE module = 'menu' AND category = 'security' AND status = 1 AND method = 'INTERNAL'),
			count(*) FILTER (WHERE module = 'menu' AND category = 'security' AND status = 0 AND method = 'PUT'),
			count(*) FILTER (WHERE module = 'notice' AND category = 'operation' AND status = 1 AND method IN ('POST','PUT','DELETE')),
			count(*) FILTER (WHERE module = 'notice' AND category = 'operation' AND status = 0 AND error_msg = 'NotFoundException'),
			coalesce(max(result) FILTER (WHERE module = 'notice' AND action = 'create' AND status = 1), ''),
			coalesce(string_agg(coalesce(params, '') || coalesce(result, ''), ' ') FILTER (WHERE module = 'notice'), '')
		FROM operation_logs
	`).Scan(&menuSuccess, &menuFailure, &noticeSuccess, &noticeFailure, &noticeResult, &payload)
	if err != nil || menuSuccess != 3 || menuFailure != 1 || noticeSuccess != 3 || noticeFailure != 1 ||
		!strings.Contains(noticeResult, noticeID) || strings.Contains(payload, privateContent) {
		a.t.Fatalf("invalid menu/notice audit counts %d/%d, %d/%d or notice metadata: %v", menuSuccess, menuFailure, noticeSuccess, noticeFailure, err)
	}
}
