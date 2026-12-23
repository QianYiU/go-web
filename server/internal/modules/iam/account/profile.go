package account

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"

	"go-web/server/internal/db"
	"go-web/server/internal/modules/iam/accessview"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/shared/security"
)

func (s *Service) Profile(ctx context.Context, id int64) (Profile, error) {
	user, err := s.store.Queries().AccountByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Profile{}, &httpx.APIError{Code: http.StatusNotFound, Message: "User not found"}
	}
	if err != nil {
		return Profile{}, err
	}
	return ProfileFromUser(user), nil
}

// WithAccess reads the profile and all role, permission and menu grants at
// the same point in time, including during a concurrent assignment change.
func (s *Service) WithAccess(ctx context.Context, id int64) (ProfileWithAccess, error) {
	var result ProfileWithAccess
	err := s.store.WithTxOptions(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(q *db.Queries) error {
		user, err := q.AccountByID(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return &httpx.APIError{Code: http.StatusNotFound, Message: "User not found"}
		}
		if err != nil {
			return err
		}
		result.Profile = ProfileFromUser(user)
		result.Relations, err = accessview.Load(ctx, q, id)
		return err
	})
	if err != nil {
		return ProfileWithAccess{}, err
	}
	return result, nil
}

func (s *Service) UpdateProfile(ctx context.Context, actor security.Actor, input UpdateProfileInput) (ProfileWithAccess, error) {
	var result ProfileWithAccess
	err := s.store.WithTxScope(ctx, pgx.TxOptions{}, func(q *db.Queries, tx pgx.Tx) error {
		if err := security.LockAccounts(ctx, tx, []int64{actor.ID}, []string{actor.SessionID}, nil); err != nil {
			return err
		}
		current, err := security.Revalidate(ctx, tx, actor)
		if err != nil {
			return err
		}
		user, err := q.AccountByID(ctx, current.ID)
		if err != nil {
			return err
		}
		args, err := input.Apply(user)
		if err != nil {
			return err
		}
		user, err = q.AccountUpdateProfile(ctx, args)
		if err != nil {
			return IdentityConflict(err)
		}
		result.Profile = ProfileFromUser(user)
		result.Relations, err = accessview.Load(ctx, q, current.ID)
		if err != nil {
			return err
		}
		return s.audit.Security(ctx, tx, auditwrite.Identity{ID: current.ID, Username: current.Username}, auditwrite.Event{
			Module: "users", Action: "update-profile", TargetID: result.ID,
		})
	})
	if err != nil {
		return ProfileWithAccess{}, err
	}
	return result, nil
}
