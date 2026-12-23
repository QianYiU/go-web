package security

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/shared/auditwrite"
)

// LockAccounts is also used without a policy lock for login, refresh and
// logout. Pass the complete set at once. SQL orders and deduplicates the rows,
// including any sessions matched by both a user and an explicit session ID.
func LockAccounts(ctx context.Context, tx pgx.Tx, userIDs []int64, sessionIDs []string, allSessionsOf []int64) error {
	return lockAccounts(ctx, tx, Actor{}, userIDs, sessionIDs, allSessionsOf)
}

func lockAccounts(ctx context.Context, tx pgx.Tx, actor Actor, userIDs []int64, sessionIDs []string, allSessionsOf []int64) error {
	q := db.New(tx)
	users := append(append([]int64{}, userIDs...), allSessionsOf...)
	if actor.ID != 0 {
		users = append(users, actor.ID)
	}
	if err := q.SecurityLockUsers(ctx, users); err != nil {
		return err
	}
	if actor.ID == 0 && len(sessionIDs) == 0 && len(allSessionsOf) == 0 {
		return nil
	}
	sessions := make([]pgtype.UUID, len(sessionIDs))
	for i, id := range sessionIDs {
		if err := sessions[i].Scan(id); err != nil {
			return unauthorized()
		}
	}
	if actor.ID != 0 {
		var sid pgtype.UUID
		if err := sid.Scan(actor.SessionID); err != nil {
			return unauthorized()
		}
		sessions = append(sessions, sid)
	}
	rows, err := q.SecurityLockSessions(ctx, db.SecurityLockSessionsParams{SessionIds: sessions, UserIds: allSessionsOf})
	if err != nil {
		return err
	}
	if len(sessionIDs) == 0 {
		return nil
	}
	// A caller must not be able to pair a manageable user with another
	// user's device. The acting session is checked separately by Revalidate.
	owners := make(map[pgtype.UUID]int64, len(rows))
	for _, row := range rows {
		owners[row.ID] = row.UserID
	}
	for _, sid := range sessions[:len(sessionIDs)] {
		owner, ok := owners[sid]
		if !ok || (!slices.Contains(userIDs, owner) && !slices.Contains(allSessionsOf, owner)) {
			return unauthorized()
		}
	}
	return nil
}

// Targets lists managed objects. SessionIDs selects individual devices of
// those users. RevokeAll locks every target session for credential changes.
// ProhibitSelf rejects operations that target the acting account, even when
// another administrator is available.
type Targets struct {
	UserIDs, RoleIDs []int64
	SessionIDs       []string
	RevokeAll        bool
	ProhibitSelf     bool
}

// Mutation uses the supplied transaction for all business SQL. A successful
// callback must describe its security audit record before Run may commit.
type Mutation func(tx pgx.Tx, actor PolicyActor) (auditwrite.Event, error)

// Run serializes policy changes, then locks users and sessions in ascending
// order. READ COMMITTED ensures a waiter sees revocations committed by the
// previous lock holder. Context deadlines also apply while waiting for locks.
func (p *Policy) Run(ctx context.Context, actor Actor, permission string, targets Targets, mutate Mutation) error {
	if mutate == nil || p.audit == nil {
		return errors.New("security mutation and audit writer required")
	}
	return p.store.WithTxScope(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(q *db.Queries, tx pgx.Tx) error {
		if err := q.SecurityLockPolicy(ctx); err != nil {
			return err
		}
		var all []int64
		if targets.RevokeAll {
			all = targets.UserIDs
		}
		if err := lockAccounts(ctx, tx, actor, targets.UserIDs, targets.SessionIDs, all); err != nil {
			return err
		}
		current, err := Revalidate(ctx, tx, actor)
		if err != nil {
			return err
		}
		if err := current.Require(permission); err != nil {
			return err
		}
		if permission == "user:reset-password" && slices.Contains(targets.UserIDs, current.ID) {
			return forbidden("Use the change-password endpoint for your own account")
		}
		if targets.ProhibitSelf && slices.Contains(targets.UserIDs, current.ID) {
			return forbidden("You cannot disable or delete your own account")
		}
		if err := checkTargets(ctx, q, current, User, targets.UserIDs); err != nil {
			return err
		}
		if err := checkTargets(ctx, q, current, Role, targets.RoleIDs); err != nil {
			return err
		}
		identity := auditwrite.Identity{ID: current.ID, Username: current.Username}
		event, err := mutate(tx, current)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := p.audit.Security(ctx, tx, identity, event); err != nil {
			return err
		}
		return ctx.Err()
	})
}
