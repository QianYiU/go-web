package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"go-web/server/internal/db"
	"go-web/server/internal/platform/snowflake"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/testutil"
)

func TestRecoveryArguments(t *testing.T) {
	token := uuid.NewString()
	valid := "recover --datacenter 00 --worker 010 --owner-token " + token + " --confirm-owner-stopped"
	cmd, err := parse(strings.Fields(valid))
	if err != nil || cmd.node.DatacenterID != 0 || cmd.node.WorkerID != 10 || cmd.token.String() != token || !cmd.confirmed {
		t.Fatal("valid recovery arguments rejected")
	}
	for _, bad := range []string{"", "status extra", "status --worker 1", "recover", "unexpected", valid + " extra", valid + " --unknown",
		strings.Replace(valid, "00 ", "32 ", 1), strings.Replace(valid, "010 ", "-1 ", 1), strings.Replace(valid, "010 ", "", 1),
		strings.Replace(valid, token, "invalid", 1), strings.Replace(valid, "--datacenter 00", "", 1),
		strings.TrimSuffix(valid, " --confirm-owner-stopped"), valid + "=false"} {
		if _, err := parse(strings.Fields(bad)); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestAdminPostgres(t *testing.T) {
	ctx := t.Context()
	pool := testutil.NewPostgres(t)
	s := store.New(pool)
	status, err := parse([]string{"status"})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err = status.execute(ctx, s, &out); err != nil || out.String() != "[]\n" {
		t.Fatal(err, out.String())
	}
	token := uuid.NewString()
	_, err = pool.Exec(ctx, `INSERT INTO snowflake_nodes(datacenter_id,worker_id,owner_token,owner_host,owner_pid,state_directory,reservation_mode,reserved_until)
		VALUES(1,2,$1,'test',55,'','database',1710000000000)`, token)
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err = status.execute(ctx, s, &out); err != nil {
		t.Fatal(err)
	}
	var nodes []db.SnowflakeNode
	if err = json.Unmarshal(out.Bytes(), &nodes); err != nil || len(nodes) != 1 || nodes[0].OwnerToken.String() != token || nodes[0].OwnerHost != "test" || nodes[0].OwnerPid != 55 || !nodes[0].AcquiredAt.Valid {
		t.Fatal(err, out.String())
	}
	recoverCmd, err := parse([]string{"recover", "--datacenter", "1", "--worker", "2", "--owner-token", token, "--confirm-owner-stopped"})
	if err != nil {
		t.Fatal(err)
	}
	if err = recoverCmd.execute(ctx, s, &out); err != nil {
		t.Fatal(err)
	}
	if err = recoverCmd.execute(ctx, s, &out); !errors.Is(err, snowflake.ErrOwnershipLost) {
		t.Fatal(err)
	}
	nodes, err = s.Queries().SnowflakeList(ctx)
	if err != nil || len(nodes) != 1 || nodes[0].OwnerToken.Valid || !nodes[0].ReleasedAt.Valid || nodes[0].ReservedUntil.Int64 != 1710000000000 {
		t.Fatal(err, nodes)
	}
}
