package auth

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"go-web/server/internal/db"
	"go-web/server/internal/modules/iam/account"
	"go-web/server/internal/platform/logging"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/shared/password"
	"go-web/server/internal/shared/security"
)

func (s *Service) login(ctx context.Context, in loginInput, ip, agent string) (credentials, error) {
	if ip == "" {
		ip = "unknown"
	}
	ipKey, err := s.attemptKey("ip", ip)
	if err != nil {
		return credentials{}, err
	}
	if err := s.checkAttempts(ctx, ipKey, ipLimit); err != nil {
		return credentials{}, err
	}
	user, err := s.accounts.Lookup(ctx, in.Email, in.Username)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return credentials{}, err
	}
	identifier := in.Username
	if in.Email != "" {
		identifier = in.Email
	}
	ref := "identifier:" + strings.ToLower(strings.TrimSpace(identifier))
	if user.ID != 0 {
		ref = "user:" + strconv.FormatInt(user.ID, 10)
	}
	key, err := s.attemptKey("account", ref)
	if err != nil {
		return credentials{}, err
	}
	if err := s.checkAttempts(ctx, key, accountLimit); err != nil {
		return credentials{}, err
	}
	for range 2 {
		// Always perform both KDFs, even for unknown and disabled accounts.
		verified, err := s.passwords.VerifyForLogin(ctx, in.Password, user.PasswordHash)
		if errors.Is(err, password.ErrBusy) {
			return credentials{}, &httpx.APIError{Code: http.StatusServiceUnavailable, Message: password.ErrBusy.Error()}
		}
		if err != nil {
			return credentials{}, err
		}
		if !verified.Valid || user.ID == 0 || user.Status != 1 {
			if err := s.failAttempt(ctx, key, ipKey); err != nil {
				return credentials{}, err
			}
			if user.ID == 0 {
				user.Username = identifier
			}
			s.audit.Login(ctx, auditwrite.Login{User: auditwrite.Identity{ID: user.ID, Username: user.Username},
				IP: ip, UserAgent: agent, Message: "Invalid credentials"})
			return credentials{}, unauthorized("Invalid credentials")
		}
		result, retry, err := s.startSession(ctx, user, verified.UpgradedHash, in.RememberMe, ip, agent)
		if err != nil {
			return credentials{}, err
		}
		if retry != nil {
			// Never resolve a potentially renamed identifier to a different user.
			user = *retry
			continue
		}
		s.audit.Login(ctx, auditwrite.Login{User: auditwrite.Identity{ID: user.ID, Username: user.Username},
			IP: ip, UserAgent: agent, Success: true, Message: "Login successful"})
		// The session is already committed. A cache outage must not strand it.
		s.local.clear(key)
		if err := s.cache.Redis().Del(ctx, key).Err(); err != nil {
			logging.FromContext(ctx).WarnContext(ctx, "login attempt counter could not be cleared")
		}
		return result, nil
	}
	return credentials{}, unauthorized("Credentials changed; try signing in again")
}

func loginText(value string, limit int) pgtype.Text {
	value = strings.ReplaceAll(strings.ToValidUTF8(value, "�"), "\x00", "")
	if len(value) > limit {
		runes := []rune(value)
		value = string(runes[:min(len(runes), limit)])
	}
	return pgtype.Text{String: value, Valid: value != ""}
}

// startSession returns the newer credential on a concurrent password write.
// No password verification, Redis calls or login logs run under the user lock.
func (s *Service) startSession(ctx context.Context, user account.Credential, upgrade string, remember bool, ip, agent string) (credentials, *account.Credential, error) {
	var result credentials
	var retry *account.Credential
	err := s.store.WithTxScope(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(q *db.Queries, tx pgx.Tx) error {
		var sessions []int64
		if s.jwt.SingleSignOn {
			sessions = []int64{user.ID}
		}
		if err := security.LockAccounts(ctx, tx, []int64{user.ID}, nil, sessions); err != nil {
			return err
		}
		current, err := q.AccountByID(ctx, user.ID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && current.Status != 1) {
			return unauthorized("Invalid credentials")
		}
		if err != nil {
			return err
		}
		if current.PasswordHash != user.PasswordHash {
			retry = &account.Credential{ID: current.ID, Username: current.Username, Status: current.Status, PasswordHash: current.PasswordHash}
			return nil
		}
		if s.jwt.SingleSignOn {
			if err := account.RevokeSessions(ctx, tx, user.ID, "sso"); err != nil {
				return err
			}
		}
		owner := db.AuthRefreshOwnerRow{UserID: user.ID, SessionID: pgtype.UUID{Bytes: uuid.New(), Valid: true}}
		expiry := s.expiry()
		address := loginText(ip, 50)
		err = q.AuthCreateSession(ctx, db.AuthCreateSessionParams{
			ID: owner.SessionID, UserID: user.ID, ExpiresAt: expiry, ExpirationMode: s.jwt.RefreshMode,
			IsPersistent: remember, Ip: address, UserAgent: loginText(agent, 500),
		})
		if err != nil {
			return err
		}
		result, err = s.issue(ctx, q, owner, s.jwt.RefreshMode, expiry, remember)
		if err != nil {
			return err
		}
		if err := q.AuthLoginInfo(ctx, db.AuthLoginInfoParams{ID: user.ID, Ip: address, UpgradeHash: upgrade}); err != nil {
			return err
		}
		return s.audit.Security(ctx, tx, auditwrite.Identity{ID: current.ID, Username: current.Username}, auditwrite.Event{
			Module: "auth", Action: "login", TargetID: owner.SessionID.String(), Detail: map[string]any{"singleSignOn": s.jwt.SingleSignOn},
		})
	})
	if err != nil {
		return credentials{}, nil, err
	}
	return result, retry, nil
}
