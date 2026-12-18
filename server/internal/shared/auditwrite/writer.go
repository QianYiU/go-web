// Package auditwrite separates mandatory in-transaction security records from
// best-effort login and HTTP operation logs.
package auditwrite

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/platform/logging"
	"go-web/server/internal/platform/store"
)

type IDSource interface{ NextID() (int64, error) }

type Writer struct {
	store    *store.Store
	ids      IDSource
	failures atomic.Uint64
}

func New(s *store.Store, ids IDSource) *Writer { return &Writer{store: s, ids: ids} }

type Identity struct {
	ID       int64 // Zero for anonymous or system events.
	Username string
}

type Event struct {
	Module, Action, TargetID string
	Detail                   map[string]any
}

type Login struct {
	User          Identity
	IP, UserAgent string
	Success       bool
	Message       string // Public outcome label, never a raw error.
}

// Operation accepts field names and an optional response ID only. No request
// or response payloads, query values or exception messages are persisted.
type Operation struct {
	User                          Identity
	Module, Action, Category      string
	Method, URL, IP, UserAgent    string
	BodyKeys, QueryKeys           []string
	Success, SuccessInTransaction bool
	Returned                      bool
	ResultID                      string
	ErrorName                     string
	Duration                      time.Duration
}

func (w *Writer) nextID() (int64, error) {
	id, err := w.ids.NextID()
	if err != nil {
		return 0, err
	}
	if id <= 0 {
		return 0, errors.New("invalid audit record ID")
	}
	return id, nil
}

// Security must use the same transaction as the protected mutation. Return
// any error to the transaction owner, including serialization and ID failures.
func (w *Writer) Security(ctx context.Context, tx pgx.Tx, user Identity, e Event) error {
	if tx == nil || e.Module == "" || e.Action == "" || e.TargetID == "" {
		return errors.New("incomplete security audit")
	}
	params, err := securityParams(e)
	if err != nil {
		return err
	}
	id, err := w.nextID()
	if err != nil {
		return err
	}
	return db.New(tx).AuditWriteOperation(ctx, db.AuditWriteOperationParams{
		ID: id, Category: "security", UserID: userID(user), Username: text(user.Username, 100),
		Module: e.Module, Action: e.Action, Method: "INTERNAL", Url: "/" + e.Module + "/" + e.TargetID,
		Params: text(params, 2000), Status: 1, Duration: pgtype.Int4{Valid: true},
	})
}

func (w *Writer) FailureCount() uint64 { return w.failures.Load() }

func (w *Writer) failed(ctx context.Context, kind string) {
	// Driver errors can include raw SQL parameters. Never include them here.
	logging.FromContext(ctx).ErrorContext(ctx, "audit write failed", "kind", kind, "total", w.failures.Add(1))
}

func (w *Writer) Login(ctx context.Context, l Login) {
	id, err := w.nextID()
	if err != nil {
		w.failed(ctx, "login")
		return
	}
	err = w.store.Queries().AuditWriteLogin(ctx, db.AuditWriteLoginParams{
		ID: id, UserID: userID(l.User), Username: clip(l.User.Username, 100), Ip: text(l.IP, 50),
		UserAgent: text(l.UserAgent, 500), Status: status(l.Success), Message: text(l.Message, 255),
	})
	if err != nil {
		w.failed(ctx, "login")
	}
}

func (w *Writer) Operation(ctx context.Context, o Operation) {
	if o.Success && o.SuccessInTransaction {
		return
	}
	id, err := w.nextID()
	if err != nil {
		w.failed(ctx, "operation")
		return
	}
	p := operationParams(o)
	p.ID = id
	if err = w.store.Queries().AuditWriteOperation(ctx, p); err != nil {
		w.failed(ctx, "operation")
	}
}

func operationParams(o Operation) db.AuditWriteOperationParams {
	if o.Category == "" {
		o.Category = "security"
	}
	if o.BodyKeys == nil {
		o.BodyKeys = []string{}
	}
	if o.QueryKeys == nil {
		o.QueryKeys = []string{}
	}
	// Both payloads contain only strings, slices of strings and booleans.
	params, _ := json.Marshal(struct {
		Body  []string `json:"bodyKeys"`
		Query []string `json:"queryKeys"`
	}{o.BodyKeys, o.QueryKeys})
	path, _, _ := strings.Cut(o.URL, "?")
	p := db.AuditWriteOperationParams{
		Category: o.Category, UserID: userID(o.User), Username: text(o.User.Username, 100),
		Module: o.Module, Action: o.Action, Method: o.Method, Url: clip(path, 500),
		Ip: text(o.IP, 50), UserAgent: text(o.UserAgent, 500), Params: text(string(params), 2000),
		Status: status(o.Success), Duration: pgtype.Int4{Int32: int32(min(math.MaxInt32, max(0, o.Duration.Milliseconds()))), Valid: true},
	}
	if o.Success && o.Returned {
		result, _ := json.Marshal(struct {
			Returned bool   `json:"returned"`
			ID       string `json:"id,omitempty"`
		}{o.Returned, o.ResultID})
		p.Result = text(string(result), 2000)
	} else if !o.Success {
		p.ErrorMsg = text(o.ErrorName, 100)
	}
	return p
}

func userID(user Identity) pgtype.Int8 { return pgtype.Int8{Int64: user.ID, Valid: user.ID > 0} }
func text(value string, n int) pgtype.Text {
	return pgtype.Text{String: clip(value, n), Valid: value != ""}
}
func status(ok bool) int32 {
	if ok {
		return 1
	}
	return 0
}

func clip(s string, n int) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, "�"), "\x00", "")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
