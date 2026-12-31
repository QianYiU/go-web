package auditwrite

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"go-web/server/internal/platform/store"
	"go-web/server/internal/testutil"
)

type sequence struct{ atomic.Int64 }

func (s *sequence) NextID() (int64, error) { return s.Add(1), nil }

type failedID struct{}

func (failedID) NextID() (int64, error) { return 0, errors.New("private database error") }

func TestSanitize(t *testing.T) {
	detail := map[string]any{
		"user": int64(9007199254740993), "targetId": "forged",
		"entries": []map[string]string{{"api-key": "hidden", "Authorization": "hidden", "set_Cookie": "hidden", "cookie": "hidden", "verification code": "hidden", "newPassword": "hidden", "refresh-token": "hidden", "clientSecret": "hidden", "tokenHash": "hidden"}},
	}
	body, err := securityParams(Event{TargetID: "123", Detail: detail})
	if err != nil || strings.Contains(body, "hidden") || strings.Count(body, "******") != 9 || !strings.Contains(body, "9007199254740993") || !strings.Contains(body, `"targetId":"123"`) {
		t.Fatalf("audit redaction: %s %v", body, err)
	}
	if detail["targetId"] != "forged" {
		t.Fatal("modified caller's event")
	}
	if _, err := securityParams(Event{Detail: map[string]any{"invalid": make(chan int)}}); err == nil {
		t.Fatal("invalid audit must fail")
	}
}

func TestOperationMetadata(t *testing.T) {
	o := Operation{URL: "/api/users?password=hidden", Success: true, Returned: true, ResultID: "9007199254740993", BodyKeys: []string{"password"}, UserAgent: strings.Repeat("测", 501), Duration: 10 * time.Millisecond}
	p := operationParams(o)
	if p.Url != "/api/users" || p.Category != "security" || p.Params.String != `{"bodyKeys":["password"],"queryKeys":[]}` || p.Result.String != `{"returned":true,"id":"9007199254740993"}` || p.Duration.Int32 != 10 || utf8.RuneCountInString(p.UserAgent.String) != 500 {
		t.Fatalf("operation %+v", p)
	}
	empty := operationParams(Operation{Success: true})
	if empty.Result.Valid || empty.ErrorMsg.Valid {
		t.Fatalf("empty success stored an audit result or error: %+v", empty)
	}
	w := New(nil, failedID{})
	o.SuccessInTransaction = true
	w.Operation(t.Context(), o)
	if w.FailureCount() != 0 {
		t.Fatal("double audit")
	}
	o.Success = false
	w.Operation(t.Context(), o)
	w.Login(t.Context(), Login{})
	if w.FailureCount() != 2 {
		t.Fatal("ordinary audit failures must be counted")
	}
}

func TestOperationMetadataLength(t *testing.T) {
	// This complete query fits exactly when the limit counts characters, as
	// before. A quote and a newline count as two after JSON encoding.
	key := strings.Repeat("测", 1964) + "\"\n"
	p := operationParams(Operation{QueryKeys: []string{key}, Success: true, Returned: true, ResultID: "9007199254740993"})
	var exact struct{ QueryKeys []string }
	if utf8.RuneCountInString(p.Params.String) != 2000 || json.Unmarshal([]byte(p.Params.String), &exact) != nil ||
		!reflect.DeepEqual(exact.QueryKeys, []string{key}) {
		t.Fatalf("exact limit count = %d, keys retained = %d", utf8.RuneCountInString(p.Params.String), len(exact.QueryKeys))
	}

	tooLong := strings.Repeat("测", 2001)
	p = operationParams(Operation{
		BodyKeys: []string{"password", tooLong}, QueryKeys: []string{"令牌"},
		Success: true, Returned: true, ResultID: tooLong,
	})
	var limited struct {
		BodyKeys, QueryKeys []string
		OmittedKeys         int
	}
	if utf8.RuneCountInString(p.Params.String) > 2000 || json.Unmarshal([]byte(p.Params.String), &limited) != nil ||
		!reflect.DeepEqual(limited.BodyKeys, []string{"password"}) || !reflect.DeepEqual(limited.QueryKeys, []string{"令牌"}) ||
		limited.OmittedKeys != 1 || p.Result.String != `{"returned":true}` {
		t.Fatalf("invalid bounded metadata: %q, %q", p.Params.String, p.Result.String)
	}
}

func TestSecurityAuditPreservesLongRedactedDetail(t *testing.T) {
	pool := testutil.NewPostgres(t)
	s := store.New(pool)
	w := New(s, &sequence{})
	detail := strings.Repeat("授权变更", 700)
	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		return w.Security(t.Context(), tx, Identity{}, Event{
			Module: "role", Action: "change", TargetID: "9007199254740993",
			Detail: map[string]any{"note": detail, "nested": []map[string]string{{"refresh-token": "private"}}},
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := pool.QueryRow(t.Context(), "SELECT params FROM operation_logs").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	var got struct {
		TargetID, Note string
		Nested         []map[string]string
	}
	if err := json.Unmarshal([]byte(stored), &got); err != nil {
		t.Fatalf("security audit is invalid JSON at %d characters: %v", utf8.RuneCountInString(stored), err)
	}
	if got.TargetID != "9007199254740993" || got.Note != detail ||
		!reflect.DeepEqual(got.Nested, []map[string]string{{"refresh-token": "******"}}) {
		t.Fatal("security audit lost detail or redaction")
	}
}

func TestPostgresAuditWrites(t *testing.T) {
	pool := testutil.NewPostgres(t)
	ctx := t.Context()
	w := New(store.New(pool), &sequence{})
	user := Identity{ID: 1, Username: "test"}
	w.Login(ctx, Login{User: user, Success: true, IP: "127.0.0.1", Message: "ok"})
	w.Login(ctx, Login{User: Identity{Username: "unknown"}, Message: "rejected"})
	op := Operation{User: user, Module: "notice", Action: "update", Method: "POST", URL: "/api/notice?secret=hidden", Category: "operation", Success: true, BodyKeys: []string{"token"}}
	w.Operation(ctx, op)
	op.Category = "security"
	op.SuccessInTransaction = true
	w.Operation(ctx, op)
	op.Success = false
	op.ErrorName = "ForbiddenException"
	w.Operation(ctx, op)
	var ok bool
	err := pool.QueryRow(ctx, `
		SELECT (SELECT count(*)=2 AND bool_and(login_type=1)
			AND bool_or(user_id=1 AND status=1 AND ip='127.0.0.1')
			AND bool_or(user_id IS NULL AND username='unknown' AND status=0 AND message='rejected') FROM login_logs)
		AND (SELECT count(*)=2 AND bool_and(url='/api/notice' AND params LIKE '%token%')
			AND bool_or(category='operation' AND status=1 AND result IS NULL AND error_msg IS NULL)
			AND bool_or(category='security' AND status=0 AND error_msg='ForbiddenException' AND result IS NULL) FROM operation_logs)`).Scan(&ok)
	if err != nil || !ok || w.FailureCount() != 0 {
		t.Fatalf("stored audit %v, failed %d: %v", ok, w.FailureCount(), err)
	}
	op.Category = "invalid"
	w.Operation(ctx, op)
	if w.FailureCount() != 1 {
		t.Fatal("database write failure was hidden")
	}
}
