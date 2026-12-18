// Command snowflake lists registrations or releases one stopped owner.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/joho/godotenv"

	"go-web/server/internal/db"
	"go-web/server/internal/platform/config"
	"go-web/server/internal/platform/snowflake"
	"go-web/server/internal/platform/store"
)

var usage = errors.New("usage: snowflake status | recover --datacenter <0-31> --worker <0-31> --owner-token <uuid> --confirm-owner-stopped")

type command struct {
	status    bool
	node      snowflake.Config
	token     uuid.UUID
	confirmed bool
}

func parse(args []string) (command, error) {
	if len(args) == 1 && args[0] == "status" {
		return command{status: true}, nil
	}
	if len(args) == 0 || args[0] != "recover" {
		return command{}, usage
	}
	fs := flag.NewFlagSet("recover", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	data := fs.String("datacenter", "", "")
	worker := fs.String("worker", "", "")
	owner := fs.String("owner-token", "", "")
	confirmed := fs.Bool("confirm-owner-stopped", false, "")
	if fs.Parse(args[1:]) != nil || fs.NArg() != 0 || !*confirmed {
		return command{}, usage
	}
	d, err := strconv.Atoi(*data)
	if err != nil || d < 0 || d > 31 {
		return command{}, usage
	}
	w, err := strconv.Atoi(*worker)
	if err != nil || w < 0 || w > 31 {
		return command{}, usage
	}
	token, err := uuid.Parse(*owner)
	if err != nil || len(*owner) != 36 || token == uuid.Nil {
		return command{}, usage
	}
	return command{node: snowflake.Config{DatacenterID: d, WorkerID: w}, token: token, confirmed: *confirmed}, nil
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "snowflake:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	cmd, err := parse(args)
	if err != nil {
		return err
	}
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("cannot load .env")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	pool, err := store.OpenPool(ctx, config.Database{URL: os.Getenv("DATABASE_URL"), PoolMax: 1, StatementTimeout: 5 * time.Second})
	if err != nil {
		return err
	}
	defer pool.Close()
	return cmd.execute(ctx, store.New(pool), os.Stdout)
}

func (c command) execute(ctx context.Context, s *store.Store, out io.Writer) error {
	if c.status {
		nodes, err := s.Queries().SnowflakeList(ctx)
		if err != nil {
			return errors.New("cannot list snowflake nodes")
		}
		if nodes == nil {
			nodes = []db.SnowflakeNode{}
		}
		return json.NewEncoder(out).Encode(nodes)
	}
	if err := snowflake.Recover(ctx, s, c.node, c.token, c.confirmed); err != nil {
		return err
	}
	_, err := fmt.Fprintln(out, "Node released. Reservation retained.")
	return err
}
