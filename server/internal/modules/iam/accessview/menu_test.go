package accessview

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
)

func parent(id int64) pgtype.Int8 { return pgtype.Int8{Int64: id, Valid: true} }

func TestMenuTree(t *testing.T) {
	rows := []db.Menu{
		{ID: 12, ParentID: parent(2)}, {ID: 8, ParentID: parent(2)},
		{ID: 19, ParentID: parent(2), Order: pgtype.Int4{Int32: -1, Valid: true}},
		{ID: 10}, {ID: 2}, {ID: 12, ParentID: parent(2)},
		{ID: 21, ParentID: parent(22)}, {ID: 22, ParentID: parent(21)},
		{ID: 23, ParentID: parent(99)}, {ID: 24, ParentID: parent(24)},
	}
	tree := BuildMenuTree(rows)
	if len(tree) != 2 || tree[0].ID != 2 || tree[1].ID != 10 {
		t.Fatalf("unexpected roots: %+v", tree)
	}
	children := tree[0].Children
	if len(children) != 3 || children[0].ID != 19 || children[1].ID != 8 || children[2].ID != 12 {
		t.Fatalf("unexpected order or duplicates: %+v", children)
	}
	if roots := BuildMenuTree(nil); roots == nil || len(roots) != 0 {
		t.Fatal("empty menu must serialize as an array")
	}
}

func TestProjectionJSON(t *testing.T) {
	ts := pgtype.Timestamp{Valid: true, Time: time.Date(2026, 12, 15, 8, 0, 0, 123456789, time.FixedZone("SGT", 8*3600))}
	flag := pgtype.Bool{Bool: true, Valid: true}
	str := func(s string) pgtype.Text { return pgtype.Text{String: s, Valid: true} }
	const id = 9223372036854775807
	node := MenuResponse(db.Menu{
		ID: id, ParentID: parent(99), Name: "用户", Code: "user", Type: 2, Status: 1,
		Hidden: flag, Disabled: flag, KeepAlive: flag, Affix: flag, Path: str(""),
		Info: str("info"), Caption: str("caption"), Desc: str("desc"), Auth: str(" user:view, user:update "),
		ExternalLink: str("https://example.com"), CreatedAt: ts, UpdatedAt: ts,
	})
	assertJSON(t, node, `{
		"id":"9223372036854775807","parentId":"99","name":"用户","code":"user","type":2,"status":1,"order":0,
		"path":null,"icon":null,"component":null,"redirect":null,"hidden":true,"disabled":true,"keepAlive":true,"affix":true,
		"externalLink":"https://example.com","caption":"caption","info":"info","desc":"desc","auth":["user:view","user:update"],
		"createdAt":"2026-12-15T00:00:00.123Z","updatedAt":"2026-12-15T00:00:00.123Z"}`)
	assertJSON(t, MenuResponse(db.Menu{ID: 1, Info: str(""), Auth: str(""), CreatedAt: ts, UpdatedAt: ts}), `{
		"id":"1","parentId":null,"name":"","code":"","type":0,"status":0,"order":0,
		"path":null,"icon":null,"component":null,"redirect":null,"hidden":false,"disabled":false,"keepAlive":false,"affix":false,
		"externalLink":null,"caption":null,"createdAt":"2026-12-15T00:00:00.123Z","updatedAt":"2026-12-15T00:00:00.123Z"}`)
	assertJSON(t, item(id, "角色", "role", 1, pgtype.Text{}, ts, ts), `{
		"id":"9223372036854775807","name":"角色","code":"role","status":1,"desc":null,
		"createdAt":"2026-12-15T00:00:00.123Z","updatedAt":"2026-12-15T00:00:00.123Z"}`)
	if desc := item(id, "", "", 1, str(""), ts, ts).Desc; desc == nil || *desc != "" {
		t.Fatal("empty relation description must remain an empty string")
	}
}

func assertJSON(t *testing.T, v any, want string) {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var actual, expected any
	if json.Unmarshal(raw, &actual) != nil || json.Unmarshal([]byte(want), &expected) != nil || !reflect.DeepEqual(actual, expected) {
		t.Fatalf("got %s, want %s", raw, want)
	}
}
