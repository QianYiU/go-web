package account

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"

	"go-web/server/internal/db"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/shared/identity"
	"go-web/server/internal/shared/password"
	"go-web/server/internal/shared/security"
)

// RevokeSessions requires the caller to hold the user's row lock and commit
// the matching security audit in this transaction. Preserve earlier reasons.
func RevokeSessions(ctx context.Context, tx pgx.Tx, id int64, reason string) error {
	return db.New(tx).AccountRevokeSessions(ctx, db.AccountRevokeSessionsParams{UserID: id, Reason: reason})
}

func (s *Service) ChangePassword(ctx context.Context, actor security.Actor, oldPassword, newPassword string) error {
	if err := password.Validate(newPassword); err != nil {
		return invalid("password", err.Error())
	}
	var next string
	denied := &httpx.APIError{Code: http.StatusUnauthorized, Message: "Invalid password"}
	for range 2 {
		original, err := s.store.Queries().AccountByID(ctx, actor.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return denied
		}
		if err != nil {
			return err
		}
		ok, err := s.passwords.Verify(ctx, oldPassword, original.PasswordHash)
		if err != nil {
			return passwordError(err)
		}
		if !ok {
			return denied
		}
		if next == "" {
			next, err = s.passwords.Hash(ctx, newPassword)
			if err != nil {
				return passwordError(err)
			}
		}
		// A concurrent login can upgrade the stored hash without changing the
		// password. Release all locks before verifying the new hash once.
		var changed bool
		err = s.store.WithTxScope(ctx, pgx.TxOptions{}, func(q *db.Queries, tx pgx.Tx) error {
			if err := security.LockAccounts(ctx, tx, nil, []string{actor.SessionID}, []int64{actor.ID}); err != nil {
				return err
			}
			current, err := security.Revalidate(ctx, tx, actor)
			if err != nil {
				return err
			}
			n, err := q.AccountReplacePassword(ctx, db.AccountReplacePasswordParams{
				ID: current.ID, NewHash: next, ExpectedHash: original.PasswordHash,
			})
			if err != nil || n == 0 {
				return err
			}
			changed = true
			if err := RevokeSessions(ctx, tx, current.ID, "password-change"); err != nil {
				return err
			}
			return s.audit.Security(ctx, tx, auditwrite.Identity{ID: current.ID, Username: current.Username},
				auditwrite.Event{Module: "users", Action: "change-password", TargetID: strconv.FormatInt(current.ID, 10)})
		})
		if err != nil || changed {
			return err
		}
	}
	return &httpx.APIError{Code: http.StatusUnauthorized, Message: "Password changed; try again"}
}

// ResetPassword handles an administrator's reset of another account.
// Policy.Run rechecks the actor, target and permission after acquiring locks.
func (s *Service) ResetPassword(ctx context.Context, actor security.Actor, id int64, plaintext string) error {
	if actor.ID == id {
		return &httpx.APIError{Code: 403, Message: "Use the change-password endpoint for your own account"}
	}
	if err := password.Validate(plaintext); err != nil {
		return invalid("password", err.Error())
	}
	hash, err := s.passwords.Hash(ctx, plaintext)
	if err != nil {
		return passwordError(err)
	}
	return security.New(s.store, s.audit).Run(ctx, actor, "user:reset-password", security.Targets{UserIDs: []int64{id}, RevokeAll: true},
		func(tx pgx.Tx, _ security.PolicyActor) (auditwrite.Event, error) {
			return auditwrite.Event{Module: "users", Action: "reset-password", TargetID: strconv.FormatInt(id, 10)}, reset(ctx, tx, id, hash)
		})
}

func reset(ctx context.Context, tx pgx.Tx, id int64, hash string) error {
	n, err := db.New(tx).AccountResetPassword(ctx, db.AccountResetPasswordParams{ID: id, PasswordHash: hash})
	if err != nil {
		return err
	}
	if n == 0 {
		return &httpx.APIError{Code: 404, Message: "User not found"}
	}
	return RevokeSessions(ctx, tx, id, "password-reset")
}

// ResetFromEmail accepts a previously verified challenge snapshot. The
// challenge consumer must bind it to the account, email and password hash.
func (s *Service) ResetFromEmail(ctx context.Context, original Credential, email, plaintext string) (bool, error) {
	if err := password.Validate(plaintext); err != nil {
		return false, invalid("password", err.Error())
	}
	hash, err := s.passwords.Hash(ctx, plaintext)
	if err != nil {
		return false, passwordError(err)
	}
	changed := false
	err = s.store.WithTxScope(ctx, pgx.TxOptions{}, func(q *db.Queries, tx pgx.Tx) error {
		if err := security.LockAccounts(ctx, tx, nil, nil, []int64{original.ID}); err != nil {
			return err
		}
		user, err := q.AccountByID(ctx, original.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		currentEmail, valid := identity.NormalizeEmail(user.Email)
		if user.Status != 1 || !valid || currentEmail != email || user.PasswordHash != original.PasswordHash {
			return nil
		}
		if err := reset(ctx, tx, user.ID, hash); err != nil {
			return err
		}
		changed = true
		return s.audit.Security(ctx, tx, auditwrite.Identity{ID: user.ID, Username: user.Username},
			auditwrite.Event{Module: "auth", Action: "reset-password-by-email", TargetID: strconv.FormatInt(user.ID, 10)})
	})
	return err == nil && changed, err
}
