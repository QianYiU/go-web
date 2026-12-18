// Package security resolves current database-backed principals and enforces
// management scope inside serialized policy transactions.
package security

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/httpx"
)

type Policy struct {
	store *store.Store
	audit *auditwrite.Writer
}

func New(s *store.Store, audit *auditwrite.Writer) *Policy {
	return &Policy{store: s, audit: audit}
}

// Actor represents a validated, current database session, never unverified claims.
type Actor struct {
	ID           int64
	SessionID    string
	Username     string
	Roles        []string
	Permissions  []string
	IsSuperAdmin bool
}

// PolicyActor additionally carries enabled permission and menu IDs for grants.
type PolicyActor struct {
	Actor
	PermissionIDs []int64
	MenuIDs       []int64
}

func unauthorized() error {
	return &httpx.APIError{Code: http.StatusUnauthorized, Message: "Invalid or revoked session"}
}

func forbidden(message string) error {
	return &httpx.APIError{Code: http.StatusForbidden, Message: message}
}

// Current follows token verification. The session, account and active grants
// are read together on each request, without an authorization cache.
func (p *Policy) Current(ctx context.Context, userID int64, sessionID string) (Actor, error) {
	current, err := resolve(ctx, p.store.Queries(), Actor{ID: userID, SessionID: sessionID}, false)
	return current.Actor, err
}

// Scope reloads active grant IDs for read-only role and menu views.
func (p *Policy) Scope(ctx context.Context, actor Actor) (PolicyActor, error) {
	return resolve(ctx, p.store.Queries(), actor, true)
}

// Revalidate reloads the subject after LockAccounts for self-service writes.
func Revalidate(ctx context.Context, tx pgx.Tx, actor Actor) (PolicyActor, error) {
	return resolve(ctx, db.New(tx), actor, true)
}

func resolve(ctx context.Context, q *db.Queries, actor Actor, withScope bool) (PolicyActor, error) {
	var sid pgtype.UUID
	if actor.ID <= 0 || sid.Scan(actor.SessionID) != nil {
		return PolicyActor{}, unauthorized()
	}
	row, err := q.SecurityActor(ctx, db.SecurityActorParams{UserID: actor.ID, SessionID: sid, WithScope: withScope})
	if errors.Is(err, pgx.ErrNoRows) {
		return PolicyActor{}, unauthorized()
	}
	if err != nil {
		return PolicyActor{}, err
	}
	return PolicyActor{
		Actor:         Actor{ID: row.ID, SessionID: sid.String(), Username: row.Username, Roles: row.Roles, Permissions: row.Permissions, IsSuperAdmin: row.IsSuperAdmin},
		PermissionIDs: row.PermissionIds, MenuIDs: row.MenuIds,
	}, nil
}

// Require never treats a system role as a substitute for an enabled permission.
func (a Actor) Require(permission string) error {
	if permission == "" || !slices.Contains(a.Permissions, permission) {
		return forbidden("Insufficient permissions")
	}
	return nil
}

func (a Actor) RequireSuperAdmin() error {
	if !a.IsSuperAdmin {
		return forbidden("Only the system administrator can manage permission definitions")
	}
	return nil
}

// RequireQueuedActor rechecks a manual job's initiator without an HTTP session.
// The caller supplies all additional permissions required by the handler.
func RequireQueuedActor(ctx context.Context, tx pgx.Tx, userID int64, permissions ...string) (auditwrite.Identity, error) {
	q := db.New(tx)
	if err := q.SecurityLockPolicy(ctx); err != nil {
		return auditwrite.Identity{}, err
	}
	if err := q.SecurityLockUsers(ctx, []int64{userID}); err != nil {
		return auditwrite.Identity{}, err
	}
	row, err := q.SecurityQueuedActor(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return auditwrite.Identity{}, forbidden("Inactive task initiator")
	}
	if err != nil {
		return auditwrite.Identity{}, err
	}
	actor := Actor{Permissions: row.Permissions}
	for _, permission := range append([]string{"scheduled-task:run"}, permissions...) {
		if err := actor.Require(permission); err != nil {
			return auditwrite.Identity{}, err
		}
	}
	return auditwrite.Identity{ID: row.ID, Username: row.Username}, nil
}
