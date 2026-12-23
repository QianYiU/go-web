package passwordreset

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"go-web/server/internal/modules/iam/account"
	"go-web/server/internal/platform/cache"
	"go-web/server/internal/shared/adminform"
	"go-web/server/internal/shared/httpx"
	"go-web/server/internal/shared/identity"
	"go-web/server/internal/shared/password"
)

type Accounts interface {
	Lookup(ctx context.Context, email, username string) (account.Credential, error)
	ResetFromEmail(ctx context.Context, original account.Credential, email, plaintext string) (bool, error)
}

type Sender interface {
	Enabled() bool
	Submit(email, code string) error
}

type Service struct {
	accounts Accounts
	cache    *cache.Client
	sender   Sender
	secret   []byte
}

func New(accounts Accounts, c *cache.Client, sender Sender, refreshSecret string) *Service {
	return &Service{accounts: accounts, cache: c, sender: sender, secret: []byte(refreshSecret)}
}

func (s *Service) RequestCode(ctx context.Context, rawEmail string) error {
	email, ok := identity.NormalizeEmail(rawEmail)
	if !ok {
		return adminform.Invalid("email", "Invalid email format")
	}
	if s.sender == nil || !s.sender.Enabled() {
		return &httpx.APIError{Code: http.StatusServiceUnavailable, Message: "Password reset email is unavailable"}
	}
	key, err := s.key(email)
	if err != nil {
		return err
	}
	user, err := s.activeAccount(ctx, email)
	if err != nil {
		return err
	}
	code, err := newCode()
	if err != nil {
		return unavailable(err)
	}
	issued, err := s.issue(ctx, key, s.codeDigest(email, code, user))
	if err != nil {
		return unavailable(err)
	}
	if issued && user.ID != 0 {
		if err := s.sender.Submit(email, code); err != nil {
			// The sender handles SMTP in its workers. Buffer and delivery
			// failures stay private and no email or code enters the logs.
			slog.WarnContext(ctx, "password reset email could not be submitted")
		}
	}
	return nil
}

func (s *Service) Reset(ctx context.Context, rawEmail, code, plaintext string) error {
	email, ok := identity.NormalizeEmail(rawEmail)
	if !ok {
		return adminform.Invalid("email", "Invalid email format")
	}
	code = strings.TrimSpace(code)
	if len(code) != 6 || strings.Trim(code, "0123456789") != "" {
		return adminform.Invalid("verificationCode", "Enter a six-digit verification code")
	}
	if err := password.Validate(plaintext); err != nil {
		return adminform.Invalid("password", err.Error())
	}
	key, err := s.key(email)
	if err != nil {
		return err
	}
	user, err := s.activeAccount(ctx, email)
	if err != nil {
		return err
	}
	consumed, err := s.consume(ctx, key, s.codeDigest(email, code, user))
	if err != nil {
		return unavailable(err)
	}
	invalidCode := &httpx.APIError{Code: http.StatusBadRequest, Message: "Invalid or expired verification code"}
	if !consumed || user.ID == 0 {
		return invalidCode
	}
	changed, err := s.accounts.ResetFromEmail(ctx, user, email, plaintext)
	if err != nil {
		return err
	}
	if !changed {
		return invalidCode
	}
	return nil
}

func (s *Service) key(email string) (string, error) {
	if s.cache == nil || len(s.secret) < 32 {
		return "", unavailable(nil)
	}
	key, err := s.challengeKey(email)
	if err != nil {
		return "", unavailable(err)
	}
	return key, nil
}

func (s *Service) activeAccount(ctx context.Context, email string) (account.Credential, error) {
	user, err := s.accounts.Lookup(ctx, email, "")
	if errors.Is(err, pgx.ErrNoRows) {
		return account.Credential{}, nil
	}
	if err != nil {
		return account.Credential{}, err
	}
	if user.Status != 1 {
		return account.Credential{}, nil
	}
	return user, nil
}

func unavailable(cause error) *httpx.APIError {
	return &httpx.APIError{Code: http.StatusServiceUnavailable, Message: "Password reset is unavailable", Cause: cause}
}
