package position

import (
	"testing"

	"go-web/server/internal/shared/adminform/admintest"
)

func TestPositionHTTPPostgres(t *testing.T) {
	f := admintest.New(t, New)
	f.Do(t, "owner", "POST", "/position", `{"name":"","code":"a"}`, 400)
	const input = `{"name":"Engineer","code":"eng","order":"-1","status":0}`
	row := f.Do(t, "owner", "POST", "/position", input, 201).(map[string]any)
	id := row["id"].(string)
	path := "/position/" + id
	f.Do(t, "owner", "POST", "/position", input, 409)
	f.Do(t, "owner", "POST", "/position", `{"name":"Manager","code":"manager"}`, 201)
	f.Do(t, "owner", "PUT", path, `{"code":"manager"}`, 409)
	f.Do(t, "owner", "PUT", path, `{"code":"developer","desc":"Technical"}`, 200)
	got := f.Do(t, "owner", "GET", path, "", 200).(map[string]any)
	if got["code"] != "developer" || got["desc"] != "Technical" || got["order"] != float64(-1) || got["status"] != float64(0) {
		t.Fatalf("position %v", got)
	}
	if len(f.Do(t, "owner", "GET", "/position", "", 200).([]any)) != 2 {
		t.Fatal("missing positions")
	}
	_, err := f.Pool.Exec(t.Context(), `INSERT INTO user_positions(user_id,position_id) SELECT 1,id FROM positions WHERE code='developer'`)
	if err != nil {
		t.Fatal(err)
	}
	f.Do(t, "owner", "DELETE", path, "", 200)
	f.Do(t, "owner", "DELETE", path, "", 404)
	var ok bool
	err = f.Pool.QueryRow(t.Context(), `SELECT NOT EXISTS(SELECT 1 FROM user_positions)
		AND (SELECT count(*) FILTER (WHERE status=1)=4
			AND count(*) FILTER (WHERE status=1 AND action='delete' AND result IS NULL AND error_msg IS NULL)=1
			AND count(*) FILTER (WHERE status=1 AND result::jsonb->>'id'=$1)=2
			AND count(*) FILTER (WHERE status=0 AND result IS NULL AND error_msg='BadRequestException')=1
			AND count(*) FILTER (WHERE status=0 AND result IS NULL AND error_msg='ConflictException')=2
			AND count(*) FILTER (WHERE status=0 AND result IS NULL AND error_msg='NotFoundException')=1
			FROM operation_logs WHERE module='position' AND category='operation')`, id).Scan(&ok)
	if err != nil || !ok {
		t.Fatalf("position cascade or ordinary audit failed, %v", err)
	}
}
