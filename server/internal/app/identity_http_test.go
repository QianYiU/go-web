package app_test

import (
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5/pgxpool"
)

func (a *liveAPI) usersAndSessions(pool *pgxpool.Pool) {
	a.t.Helper()
	admin, adminCookie := a.token, a.cookie
	const original = "Managed83-Initial"
	const replaced = "Managed94-Reset"
	member := map[string]string{"email": " Managed@Example.org ", "username": "managed", "password": original}
	body := jsonBody(member)
	user := a.ok("POST /users", "", body).(map[string]any)
	id := user["id"].(string)
	if user["email"] != "managed@example.org" || user["passwordHash"] != nil || user["status"] != float64(1) {
		a.t.Fatalf("invalid user response: %v", user)
	}
	a.call("POST /users", "", body, http.StatusConflict)
	page := a.ok("GET /users?page=1&pageSize=1&keyword=managed", "", "").(map[string]any)
	entries := page["list"].([]any)
	if page["total"] != float64(1) || len(entries) != 1 || entries[0].(map[string]any)["id"] != id {
		a.t.Fatalf("invalid filtered user page: %v", page)
	}
	detail := a.ok("GET /users/:id", id, "").(map[string]any)
	if actions := detail["allowedActions"].([]any); !slices.Contains(actions, any("resetPassword")) {
		a.t.Fatalf("administrator cannot reset managed user: %v", detail)
	}
	updated := a.ok("PUT /users/:id", id, `{"nickname":"Managed user","gender":"2","deptId":null}`).(map[string]any)
	if updated["username"] != "managed" || updated["nickname"] != "Managed user" || updated["gender"] != float64(2) {
		a.t.Fatalf("invalid partial user update: %v", updated)
	}
	self := a.ok("GET /auth/me", "", "").(map[string]any)["id"].(string)
	a.call("PUT /users/:id/password", self, jsonBody(map[string]string{"password": replaced}), http.StatusForbidden)
	a.call("PUT /users/:id", self, `{"status":0}`, http.StatusForbidden)
	a.call("DELETE /users/:id", self, "", http.StatusForbidden)
	a.ok("GET /online-user", "", "")
	a.call("GET /online-user/page?pageSize=101", "", "", http.StatusBadRequest)

	a.token, a.cookie = "", nil
	a.ok("POST /auth/login", "", body)
	firstToken, firstCookie := a.token, a.cookie
	a.call("GET /online-user", "", "", http.StatusForbidden)
	a.token, a.cookie = admin, adminCookie
	sessions := a.onlineDevices(id)
	if len(sessions) != 1 {
		a.t.Fatalf("first login created %d online devices", len(sessions))
	}
	a.token, a.cookie = "", nil
	a.ok("POST /auth/login", "", body)
	secondToken, secondCookie := a.token, a.cookie
	a.token, a.cookie = admin, adminCookie
	if devices := a.onlineDevices(id); len(devices) != 2 {
		a.t.Fatalf("second login left %d online devices", len(devices))
	}
	message := a.ok("DELETE /online-user/:sessionId", sessions[0], "").(map[string]any)
	if message["message"] != "User has been kicked out" {
		a.t.Fatalf("invalid kickout response: %v", message)
	}
	a.token, a.cookie = firstToken, firstCookie
	a.call("GET /auth/me", "", "", http.StatusUnauthorized)
	a.call("POST /auth/refresh", "", "", http.StatusUnauthorized)
	a.token, a.cookie = secondToken, secondCookie
	a.ok("GET /auth/me", "", "")
	a.token, a.cookie = admin, adminCookie

	if result := a.ok("PUT /users/:id/password", id, jsonBody(map[string]string{"password": replaced})); result != nil {
		a.t.Fatalf("admin reset must return null: %v", result)
	}
	a.token, a.cookie = secondToken, secondCookie
	a.call("GET /auth/me", "", "", http.StatusUnauthorized)
	a.call("POST /auth/refresh", "", "", http.StatusUnauthorized)
	a.token, a.cookie = "", nil
	member["password"] = replaced
	a.ok("POST /auth/login", "", jsonBody(member))
	memberToken, memberCookie := a.token, a.cookie
	a.token, a.cookie = admin, adminCookie
	if result := a.ok("DELETE /users/:id", id, ""); result != nil {
		a.t.Fatalf("user delete must return null: %v", result)
	}
	if deleted := a.ok("GET /users/:id", id, "").(map[string]any); deleted["status"] != float64(0) {
		a.t.Fatalf("deleted user should have inactive status: %v", deleted)
	}
	a.token, a.cookie = memberToken, memberCookie
	a.call("GET /auth/me", "", "", http.StatusUnauthorized)
	a.call("POST /auth/refresh", "", "", http.StatusUnauthorized)
	a.token, a.cookie = admin, adminCookie
	if devices := a.onlineDevices(id); len(devices) != 0 {
		a.t.Fatalf("deleted user still has %d online devices", len(devices))
	}
	var valid bool
	err := pool.QueryRow(a.t.Context(), `SELECT
		count(*) FILTER (WHERE module='users' AND action IN ('create','update','reset-password','delete') AND status=1 AND params::jsonb->>'targetId'=$1)=4
		AND count(*) FILTER (WHERE module='auth' AND action='kickout' AND status=1 AND params::jsonb->>'targetId'=$2)=1
		FROM operation_logs WHERE category='security'`, id, sessions[0]).Scan(&valid)
	if err != nil || !valid {
		a.t.Fatalf("missing or duplicate user and session success audits: %v", err)
	}
}

func (a *liveAPI) onlineDevices(id string) []string {
	a.t.Helper()
	page := a.ok("GET /online-user/page?pageSize=100", "", "").(map[string]any)
	var devices []string
	for _, entry := range page["list"].([]any) {
		session := entry.(map[string]any)
		if session["userId"] == id {
			devices = append(devices, session["sessionId"].(string))
		}
	}
	return devices
}
