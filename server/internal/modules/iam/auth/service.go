// Package auth issues short-lived access tokens and rotates opaque refresh
// credentials against authoritative PostgreSQL sessions.
package auth

import (
	"context"
	"net/http"

	"go-web/server/internal/modules/iam/account"
	"go-web/server/internal/platform/cache"
	"go-web/server/internal/platform/config"
	"go-web/server/internal/platform/store"
	"go-web/server/internal/shared/auditwrite"
	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/shared/password"
	"go-web/server/internal/shared/security"
)

type loginVerifier interface {
	VerifyForLogin(context.Context, string, string) (password.LoginResult, error)
}

type Service struct {
	jwt        config.JWT
	cookiePath string
	secure     bool
	store      *store.Store
	accounts   *account.Service
	policy     *security.Policy
	passwords  loginVerifier
	audit      *auditwrite.Writer
	ids        auditwrite.IDSource
	cache      *cache.Client
	local      localCounters
}

func New(cfg config.Config, s *store.Store, accounts *account.Service, policy *security.Policy, passwords *password.Hasher, audit *auditwrite.Writer, ids auditwrite.IDSource, cache *cache.Client) *Service {
	return &Service{
		jwt: cfg.JWT, cookiePath: "/" + cfg.HTTP.APIPrefix + "/auth", secure: cfg.Environment == "production",
		store: s, accounts: accounts, policy: policy, passwords: passwords, audit: audit, ids: ids, cache: cache,
	}
}

func unauthorized(message string) error {
	return &httpx.APIError{Code: http.StatusUnauthorized, Message: message}
}

func (s *Service) Authenticate(ctx context.Context, token string) (security.Actor, error) {
	owner, ok := s.verify(token, false)
	if !ok {
		return security.Actor{}, unauthorized("Invalid or expired access token")
	}
	return s.policy.Current(ctx, owner.UserID, owner.SessionID.String())
}
