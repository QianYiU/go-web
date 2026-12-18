package auth

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/shared/security"
)

func (s *Service) expiry() pgtype.Timestamp {
	return pgtype.Timestamp{Time: time.Now().UTC().Add(s.jwt.RefreshExpiresIn).Truncate(time.Millisecond), Valid: true}
}

func (s *Service) refresh(ctx context.Context, raw string) (credentials, error) {
	denied := unauthorized("Invalid refresh token")
	hash := s.digest(raw)
	owner, err := s.store.Queries().AuthRefreshOwner(ctx, hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return credentials{}, denied
	}
	if err != nil {
		return credentials{}, err
	}
	var next credentials
	err = s.store.WithTxScope(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(q *db.Queries, tx pgx.Tx) error {
		if err := security.LockAccounts(ctx, tx, []int64{owner.UserID}, []string{owner.SessionID.String()}, nil); err != nil {
			return err
		}
		state, err := q.AuthRefreshState(ctx, db.AuthRefreshStateParams{TokenHash: hash, ID: owner.SessionID, UserID: owner.UserID})
		if errors.Is(err, pgx.ErrNoRows) {
			return denied
		}
		if err != nil {
			return err
		}
		user := auditwrite.Identity{ID: owner.UserID, Username: state.Username}
		if state.Used || state.Invalid {
			reason := "invalid-refresh"
			if state.Used {
				reason = "refresh-replay"
			}
			// Commit the revocation and audit before translating this outcome into 401.
			return s.revoke(ctx, tx, owner, user, reason)
		}
		expiry := state.ExpiresAt
		if state.ExpirationMode == "sliding" {
			expiry = s.expiry()
		}
		if err := q.AuthConsumeRefresh(ctx, state.TokenID); err != nil {
			return err
		}
		next, err = s.issue(ctx, q, owner, state.ExpirationMode, expiry, state.IsPersistent)
		if err != nil {
			return err
		}
		if err := q.AuthSetExpiry(ctx, db.AuthSetExpiryParams{ID: owner.SessionID, ExpiresAt: expiry}); err != nil {
			return err
		}
		return s.audit.Security(ctx, tx, user, auditwrite.Event{Module: "auth", Action: "refresh", TargetID: owner.SessionID.String()})
	})
	if err != nil {
		return credentials{}, err
	}
	if next.AccessToken == "" {
		return credentials{}, denied
	}
	return next, nil
}

func (s *Service) logout(ctx context.Context, cookie, bearer string) error {
	var owner db.AuthRefreshOwnerRow
	if cookie != "" {
		row, err := s.store.Queries().AuthRefreshOwner(ctx, s.digest(cookie))
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		owner = row
	}
	if !owner.SessionID.Valid {
		var ok bool
		owner, ok = s.verify(bearer, true)
		if !ok {
			return nil
		}
	}
	return s.store.WithTxScope(ctx, pgx.TxOptions{}, func(_ *db.Queries, tx pgx.Tx) error {
		err := security.LockAccounts(ctx, tx, []int64{owner.UserID}, []string{owner.SessionID.String()}, nil)
		if err != nil {
			var apiErr *httpx.APIError
			if errors.As(err, &apiErr) && apiErr.Code == http.StatusUnauthorized {
				return nil // Already removed by session retention.
			}
			return err
		}
		return s.revoke(ctx, tx, owner, auditwrite.Identity{}, "logout")
	})
}

func (s *Service) revoke(ctx context.Context, tx pgx.Tx, owner db.AuthRefreshOwnerRow, user auditwrite.Identity, reason string) error {
	// A repeated logout with a known session is still auditable. The update
	// preserves the original revocation timestamp and reason.
	_, err := db.New(tx).AuthRevokeSession(ctx, db.AuthRevokeSessionParams{ID: owner.SessionID, UserID: owner.UserID, Reason: reason})
	if err != nil {
		return err
	}
	return s.audit.Security(ctx, tx, user, auditwrite.Event{Module: "auth", Action: reason, TargetID: owner.SessionID.String()})
}
