package snowflake

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"go-web/server/internal/db"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/testutil"
)

func onlyNode(t *testing.T, s *store.Store) db.SnowflakeNode {
	t.Helper()
	nodes, err := s.Queries().SnowflakeList(t.Context())
	if err != nil || len(nodes) != 1 {
		t.Fatalf("list nodes: count=%d err=%v", len(nodes), err)
	}
	return nodes[0]
}

func runSQL(t *testing.T, p *pgxpool.Pool, query string, args ...any) {
	t.Helper()
	if _, err := p.Exec(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func TestPostgresProcessOwnership(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cfg := Config{1, 1}
	if schema := os.Getenv("GO_WEB_SNOWFLAKE_CHILD_SCHEMA"); schema != "" {
		// Run in a separate process to exercise the database exclusivity
		// check independently of the in-process registration guard.
		pg, err := pgxpool.ParseConfig(os.Getenv("GO_WEB_TEST_DATABASE_URL"))
		if err != nil || !strings.Contains(strings.ToLower(pg.ConnConfig.Database), "test") || !regexp.MustCompile(`^go_test_[a-f0-9]{24}$`).MatchString(schema) {
			t.Fatal("invalid isolated test database or schema")
		}
		pg.ConnConfig.RuntimeParams["search_path"] = schema
		p, err := pgxpool.NewWithConfig(ctx, pg)
		if err != nil {
			t.Fatal(err)
		}
		g, err := Open(ctx, cfg, store.New(p))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = g.NextID(); err != nil {
			t.Fatal(err)
		}
		fmt.Println("claimed")
		_, _ = bufio.NewReader(os.Stdin).ReadByte()
		os.Exit(0) // Simulate a crash without Close.
	}

	p := testutil.NewPostgres(t)
	s := store.New(p)
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPostgresProcessOwnership$")
	child.Env = append(os.Environ(), "GO_WEB_SNOWFLAKE_CHILD_SCHEMA="+p.Config().ConnConfig.RuntimeParams["search_path"])
	child.Stderr = os.Stderr
	in, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if child.ProcessState == nil {
			cancel()
			_ = child.Wait()
		}
	}()
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil || line != "claimed\n" {
		t.Fatalf("subprocess registration failed: %q %v", line, err)
	}
	if _, err = Open(ctx, cfg, s); !errors.Is(err, ErrNodeOccupied) {
		t.Fatal(err)
	}
	if err = in.Close(); err != nil {
		t.Fatal(err)
	}
	if err = child.Wait(); err != nil {
		t.Fatal(err)
	}
	runSQL(t, p, `UPDATE snowflake_nodes SET acquired_at=now()-interval '365 days'`)
	if _, err = Open(ctx, cfg, s); !errors.Is(err, ErrNodeOccupied) {
		t.Fatal("crash freed node", err)
	}
	stale := onlyNode(t, s)
	token := uuid.UUID(stale.OwnerToken.Bytes)
	if !stale.ReservedUntil.Valid || stale.OwnerPid != int32(child.Process.Pid) || stale.ReservationMode != "database" || stale.StateDirectory != "" {
		t.Fatal("invalid registration metadata")
	}
	if err = Recover(ctx, s, cfg, token, false); !errors.Is(err, ErrUnconfirmed) {
		t.Fatal(err)
	}
	if err = Recover(ctx, s, cfg, uuid.New(), true); !errors.Is(err, ErrOwnershipLost) {
		t.Fatal(err)
	}
	if err = Recover(ctx, s, cfg, token, true); err != nil {
		t.Fatal(err)
	}
	g, err := Open(ctx, cfg, s)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close(context.Background())
	if _, err = Open(ctx, Config{2, 2}, s); !errors.Is(err, ErrAlreadyRegistered) {
		t.Fatal(err)
	}
	if err = Recover(ctx, s, cfg, token, true); !errors.Is(err, ErrOwnershipLost) {
		t.Fatal(err)
	}
	first, err := g.NextID()
	if err != nil || timestamp(first) <= stale.ReservedUntil.Int64 {
		t.Fatal("reused a previous reservation", err)
	}
	aborted := errors.New("rollback business operation")
	var skipped int64
	err = s.WithTxScope(ctx, pgx.TxOptions{}, func(_ *db.Queries, tx pgx.Tx) error {
		var err error
		skipped, err = g.NextID()
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "SELECT $1::bigint", skipped); err != nil {
			return err
		}
		return aborted
	})
	if !errors.Is(err, aborted) {
		t.Fatal(err)
	}
	if next, err := g.NextID(); err != nil || next <= skipped {
		t.Fatal(next, err)
	}
	if err = g.Close(ctx); err != nil {
		t.Fatal(err)
	}
	requireRejected(t, g, ErrNotRegistered)
	released := onlyNode(t, s)
	if released.OwnerToken.Valid || !released.ReleasedAt.Valid || released.ReservedUntil.Int64 <= stale.ReservedUntil.Int64 {
		t.Fatal("incorrect release")
	}
	next, err := Open(ctx, cfg, s)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close(context.Background())
	if id, err := next.NextID(); err != nil || timestamp(id) <= released.ReservedUntil.Int64 {
		t.Fatal("restart did not skip entire window", err)
	}
}

func TestPostgresLegacyAndStartupCleanup(t *testing.T) {
	ctx := t.Context()
	p := testutil.NewPostgres(t)
	s := store.New(p)
	cfg := Config{1, 1}
	runSQL(t, p, `INSERT INTO snowflake_nodes(datacenter_id,worker_id,owner_host,owner_pid,state_directory) VALUES(1,1,'legacy',1,'legacy')`)
	if _, err := Open(ctx, cfg, s); !errors.Is(err, ErrNodeOccupied) {
		t.Fatal(err)
	}
	token := uuid.New()
	runSQL(t, p, `UPDATE snowflake_nodes SET owner_token=$1`, token)
	if err := Recover(ctx, s, cfg, token, true); !errors.Is(err, ErrOwnershipLost) {
		t.Fatal(err)
	}
	if onlyNode(t, s).OwnerToken.Bytes != token {
		t.Fatal("legacy row modified")
	}
	runSQL(t, p, `UPDATE snowflake_nodes SET reservation_mode='database',owner_token=NULL,reserved_until=$1`, maxTimestamp)
	if _, err := Open(ctx, cfg, s); !errors.Is(err, ErrInvalidTimestamp) {
		t.Fatal(err)
	}
	if row := onlyNode(t, s); row.OwnerToken.Valid || row.ReservedUntil.Int64 != maxTimestamp {
		t.Fatal("failed startup left an owner or changed the reservation")
	}
}

// Drop a reply after the real transaction commits. No raw database error
// should be published, and a result paired with an error must never authorize IDs.
type lostReply struct {
	registry
	operation string
}

func (r *lostReply) claim(ctx context.Context) (int64, error) {
	n, err := r.registry.claim(ctx)
	if err == nil && r.operation == "claim" {
		return n, ErrInitialization
	}
	return n, err
}
func (r *lostReply) reserve(ctx context.Context, target int64) (int64, error) {
	n, err := r.registry.reserve(ctx, target)
	if err == nil && r.operation == "reserve" {
		return n, ErrReservationFailed
	}
	return n, err
}
func (r *lostReply) release(ctx context.Context) error {
	err := r.registry.release(ctx)
	if err == nil && r.operation == "release" {
		return ErrReleaseFailed
	}
	return err
}

func TestPostgresLostRepliesAndOwnership(t *testing.T) {
	ctx := t.Context()
	p := testutil.NewPostgres(t)
	s := store.New(p)
	cfg := Config{1, 1}
	r, err := newRegistry(cfg, s)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = open(ctx, cfg, &lostReply{r, "claim"}); !errors.Is(err, ErrInitialization) {
		t.Fatal(err)
	}
	if onlyNode(t, s).OwnerToken.Valid {
		t.Fatal("lost claim reply leaked owner")
	}
	r, err = newRegistry(cfg, s)
	if err != nil {
		t.Fatal(err)
	}
	wrapped := &lostReply{r, "release"}
	g, err := open(ctx, cfg, wrapped)
	if err != nil {
		t.Fatal(err)
	}
	if err = g.Close(ctx); !errors.Is(err, ErrReleaseFailed) {
		t.Fatal(err)
	}
	requireRejected(t, g, ErrNotRegistered)
	wrapped.operation = ""
	if err = g.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if err = g.Close(ctx); err != nil {
		t.Fatal(err)
	}

	old, err := newRegistry(cfg, s)
	if err != nil {
		t.Fatal(err)
	}
	floor, err := old.claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	fakeClock := floor + 1
	g = fixture(t, cfg, fakeClock, encode(fakeClock, cfg.node(), 0))
	g.floor = floor
	g.until = floor
	g.registry = &lostReply{old, "reserve"}
	if err = g.renew(ctx); !errors.Is(err, ErrReservationFailed) {
		t.Fatal(err)
	}
	persisted := onlyNode(t, s).ReservedUntil.Int64
	if persisted != fakeClock+999 || g.until != floor {
		t.Fatal("unconfirmed window exposed")
	}
	requireRejected(t, g, ErrExhausted)
	g.registry = old
	if err = g.renew(ctx); err != nil {
		t.Fatal(err)
	}
	requireID(t, g, encode(fakeClock, cfg.node(), 0))
	if h, err := old.reserve(ctx, floor); err != nil || h != persisted {
		t.Fatal("watermark moved backwards", err)
	}
	replacement := uuid.New()
	runSQL(t, p, `UPDATE snowflake_nodes SET owner_token=$1`, replacement)
	g.now = func() (int64, int64) { return persisted - 500, persisted - 500 }
	if err = g.renew(ctx); !errors.Is(err, ErrOwnershipLost) {
		t.Fatal(err)
	}
	requireRejected(t, g, ErrOwnershipLost)
	if err = old.release(ctx); !errors.Is(err, ErrOwnershipLost) {
		t.Fatal(err)
	}
	if row := onlyNode(t, s); row.OwnerToken.Bytes != replacement || row.ReservedUntil.Int64 != persisted {
		t.Fatal("old owner modified new registration")
	}
}

func TestPostgresCommitRollbackAndRetry(t *testing.T) {
	ctx := t.Context()
	p := testutil.NewPostgres(t)
	s := store.New(p)
	cfg := Config{0, 1}
	r, err := newRegistry(cfg, s)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.claim(ctx); err != nil {
		t.Fatal(err)
	}
	g := fixture(t, cfg, sample, encode(sample, 1, 0))
	g.until = 0
	g.registry = r
	if err = g.renew(ctx); err != nil {
		t.Fatal(err)
	}
	h := g.until
	// A deferred constraint lets UPDATE RETURNING succeed but rejects COMMIT.
	runSQL(t, p, `CREATE FUNCTION reject_reservation() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'simulated late failure'; END $$;
		CREATE CONSTRAINT TRIGGER block_commit AFTER UPDATE ON snowflake_nodes
		DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION reject_reservation()`)
	now := h - 500
	g.now = func() (int64, int64) { return now, now }
	g.candidate = func() int64 { return encode(now, 1, 0) }
	if err = g.renew(ctx); !errors.Is(err, ErrReservationFailed) {
		t.Fatal(err)
	}
	if onlyNode(t, s).ReservedUntil.Int64 != h || g.until != h {
		t.Fatal("rolled back reservation exposed")
	}
	requireID(t, g, encode(now, 1, 0))
	now = h
	requireID(t, g, encode(now, 1, 0))
	now++
	requireRejected(t, g, ErrExhausted)
	runSQL(t, p, `DROP TRIGGER block_commit ON snowflake_nodes`)
	if err = g.renew(ctx); err != nil {
		t.Fatal(err)
	}
	requireID(t, g, encode(now, 1, 0))
	if snapshot := g.Status(); snapshot.ReservationFailures != 1 || snapshot.ReservationsTotal != 2 || snapshot.Status != "up" {
		t.Fatal(snapshot)
	}
	if err = r.release(ctx); err != nil {
		t.Fatal(err)
	}
}
